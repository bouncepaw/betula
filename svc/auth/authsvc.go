// SPDX-FileCopyrightText: 2023 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2024 Danila Gorelko
// SPDX-FileCopyrightText: 2024 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2026 Danila Gorelko
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package authsvc

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"

	"golang.org/x/crypto/bcrypt"

	"git.sr.ht/~bouncepaw/betula/pkg/bxslices"
	authports "git.sr.ht/~bouncepaw/betula/ports/auth"
	"git.sr.ht/~bouncepaw/betula/types"
)

type Service struct {
	creds                authports.CredentialsRepository
	sessions             authports.SessionsRepository
	onCredentialsChanged func(context.Context) error
	ready                atomic.Bool
	registerMu           sync.Mutex
}

var _ authports.Service = (*Service)(nil)

func New(
	creds authports.CredentialsRepository,
	sessions authports.SessionsRepository,
	onCredentialsChanged func(context.Context) error,
) *Service {
	if onCredentialsChanged == nil {
		onCredentialsChanged = func(context.Context) error { return nil }
	}
	return &Service{
		creds:                creds,
		sessions:             sessions,
		onCredentialsChanged: onCredentialsChanged,
	}
}

func (svc *Service) Ready(ctx context.Context) (bool, error) {
	if svc.ready.Load() {
		return true, nil
	}
	name, hash, err := svc.creds.Credentials(ctx)
	if err != nil {
		return false, fmt.Errorf("failed to read credentials: %w", err)
	}
	ready := name.Valid && hash.Valid
	if ready {
		svc.ready.Store(true)
	}
	return ready, nil
}

func (svc *Service) Register(ctx context.Context, name, pass string) error {
	svc.registerMu.Lock()
	defer svc.registerMu.Unlock()

	ready, err := svc.Ready(ctx)
	if err != nil {
		return err
	}
	if ready {
		return authports.ErrAlreadyRegistered
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(pass), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("failed to hash password: %w", err)
	}
	if err := svc.creds.SetCredentials(ctx, name, string(hash)); err != nil {
		return fmt.Errorf("failed to set credentials: %w", err)
	}
	slog.Info("Set new credentials")
	svc.ready.Store(true)
	if err := svc.onCredentialsChanged(ctx); err != nil {
		return fmt.Errorf("failed to apply new credentials: %w", err)
	}
	return nil
}

func (svc *Service) CredentialsMatch(ctx context.Context, name, pass string) (bool, error) {
	storedName, hash, err := svc.creds.Credentials(ctx)
	if err != nil {
		return false, fmt.Errorf("failed to read credentials: %w", err)
	}
	if !storedName.Valid || !hash.Valid || name != storedName.String {
		slog.Info("Matching credentials. Name mismatch")
		return false, nil
	}
	err = bcrypt.CompareHashAndPassword([]byte(hash.String), []byte(pass))
	switch {
	case errors.Is(err, bcrypt.ErrMismatchedHashAndPassword):
		slog.Info("Matching credentials. Password mismatch")
		return false, nil
	case err != nil:
		return false, fmt.Errorf("failed to compare password hash: %w", err)
	}
	slog.Info("Credentials match")
	return true, nil
}

func (svc *Service) ResetPassword(ctx context.Context) error {
	if err := svc.creds.ResetPassword(ctx); err != nil {
		return fmt.Errorf("failed to reset password: %w", err)
	}
	svc.ready.Store(false)
	return nil
}

func (svc *Service) StartSession(ctx context.Context, userAgent string) (string, error) {
	token := rand.Text()
	if err := svc.sessions.AddSession(ctx, token, userAgent); err != nil {
		return "", fmt.Errorf("failed to add session: %w", err)
	}
	return token, nil
}

func (svc *Service) SessionValid(ctx context.Context, token string) (bool, error) {
	if token == "" {
		return false, nil
	}
	exists, err := svc.sessions.SessionExists(ctx, token)
	if err != nil {
		return false, fmt.Errorf("failed to check session existence: %w", err)
	}
	return exists, nil
}

func (svc *Service) StopSession(ctx context.Context, token string) error {
	if err := svc.sessions.StopSession(ctx, token); err != nil {
		return fmt.Errorf("failed to stop session: %w", err)
	}
	return nil
}

func (svc *Service) StopAllSessions(ctx context.Context, excludeToken string) error {
	if err := svc.sessions.StopAllSessions(ctx, excludeToken); err != nil {
		return fmt.Errorf("failed to stop sessions: %w", err)
	}
	return nil
}

func (svc *Service) Sessions(ctx context.Context, currentToken string) ([]types.Session, error) {
	sessions, err := svc.sessions.Sessions(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to load sessions: %w", err)
	}
	return markCurrentSession(currentToken, sessions), nil
}

func markCurrentSession(currentToken string, sessions []types.Session) []types.Session {
	for i, session := range sessions {
		if session.Token == currentToken {
			sessions[i].Current = true
			return bxslices.MoveElement(sessions, i, 0)
		}
	}
	return sessions
}
