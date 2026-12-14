// SPDX-FileCopyrightText: 2024 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2025 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2026 Danila Gorelko
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

// Package signing manages HTTP signatures and managing a pair of private and public keys. This package is a wrapper around Ted of the Honk's httpsig package.
package signing

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"fmt"
	"log/slog"
	"net/http"

	"git.sr.ht/~bouncepaw/betula/pkg/httpsig"
	apports "git.sr.ht/~bouncepaw/betula/ports/activitypub"
	settingsports "git.sr.ht/~bouncepaw/betula/ports/settings"
)

type Signer struct {
	meta     settingsports.MetaRepository
	actors   apports.ActorRepository
	settings func() settingsports.Snapshot

	privateKey   httpsig.PrivateKey
	publicKey    httpsig.PublicKey
	publicKeyPEM string
}

var _ apports.Signer = &Signer{}

// New reads the keys from the database and remembers them. If they are not found, it comes up with new ones and saves them.
func New(
	ctx context.Context,
	meta settingsports.MetaRepository,
	actors apports.ActorRepository,
	settings func() settingsports.Snapshot,
) (*Signer, error) {
	s := &Signer{
		meta:     meta,
		actors:   actors,
		settings: settings,
	}
	if err := s.ensureKeys(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Signer) SignRequest(rq *http.Request, content []byte) {
	keyId := s.settings().OurID() + "#main-key"
	httpsig.SignRequest(keyId, s.privateKey, rq, content)
}

func (s *Signer) PublicKey() string {
	return s.publicKeyPEM
}

func (s *Signer) setKeys(privateKeyPEM string) error {
	var err error
	s.privateKey, s.publicKey, err = httpsig.DecodeKey(privateKeyPEM)
	if err != nil {
		return fmt.Errorf("failed to decode private key PEM: %w", err)
	}

	s.publicKeyPEM, err = httpsig.EncodeKey(s.publicKey.Key)
	if err != nil {
		return fmt.Errorf("failed to encode public key PEM: %w", err)
	}
	return nil
}

func (s *Signer) ensureKeys(ctx context.Context) error {
	privKeyPEMMaybe, err := s.meta.MetaEntryNullString(ctx, settingsports.BetulaMetaPrivateKey)
	if err != nil {
		return fmt.Errorf("failed to read private key PEM: %w", err)
	}
	if privKeyPEMMaybe.Valid && privKeyPEMMaybe.String != "" {
		return s.setKeys(privKeyPEMMaybe.String)
	}

	slog.Info("Generating a new pair of RSA keys")
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return fmt.Errorf("failed to generate RSA keys: %w", err)
	}

	pem, err := httpsig.EncodeKey(priv)
	if err != nil {
		return fmt.Errorf("failed to encode private key PEM: %w", err)
	}

	if err := s.meta.SetMetaEntryString(ctx, settingsports.BetulaMetaPrivateKey, pem); err != nil {
		return fmt.Errorf("failed to save private key PEM: %w", err)
	}
	return s.setKeys(pem)
}

func (s *Signer) VerifyRequestSignature(rq *http.Request, content []byte) (keyOwner string, ok bool) {
	_, err := httpsig.VerifyRequest(rq, content, func(keyID string) (httpsig.PublicKey, error) {
		owner, pem, err := s.actors.PublicKeyByID(rq.Context(), keyID)
		keyOwner = owner
		if err != nil {
			return httpsig.PublicKey{}, err
		}
		if pem == "" {
			// The zero PublicKey has a None key type, which the underlying VerifyRequest handles well.
			return httpsig.PublicKey{}, nil
		}

		_, pub, err := httpsig.DecodeKey(pem)
		return pub, err
	})
	if err != nil {
		slog.Error("Failed to verify request signature", "uri", rq.URL.RequestURI(), "err", err)
		return "", false
	}
	return keyOwner, true
}
