// SPDX-FileCopyrightText: 2023 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2024 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2026 Danila Gorelko
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package apgw

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"

	apports "git.sr.ht/~bouncepaw/betula/ports/activitypub"
	"git.sr.ht/~bouncepaw/betula/types"
)

type Actor struct {
	ap *ActivityPub

	id                string
	inboxURL          string
	preferredUsername string
	displayedName     string
	summary           string
	publicKey         struct {
		id           string
		owner        string
		publicKeyPEM string
	}

	domain string
}

var _ apports.Actor = &Actor{}

func (ap *ActivityPub) newActor(dto types.Actor) *Actor {
	return &Actor{
		ap: ap,

		id:                dto.ID,
		inboxURL:          dto.Inbox,
		preferredUsername: dto.PreferredUsername,
		displayedName:     dto.DisplayedName,
		summary:           dto.Summary,
		publicKey: struct {
			id           string
			owner        string
			publicKeyPEM string
		}{
			id:           dto.PublicKey.ID,
			owner:        dto.PublicKey.Owner,
			publicKeyPEM: dto.PublicKey.PublicKeyPEM,
		},

		domain: dto.Domain,
	}
}

func (a *Actor) ID() string {
	return a.id
}

func (a *Actor) Acct() string {
	return fmt.Sprintf("@%s@%s", a.preferredUsername, a.domain)
}

func (a *Actor) PreferredUsername() string {
	return a.preferredUsername
}

func (a *Actor) DisplayedName() string {
	return a.displayedName
}

func (a *Actor) SendSerializedActivity(activity []byte) error {
	slog.Info("Sending activity to inbox", "inbox", a.inboxURL, "activity", string(activity))
	return a.ap.postToInbox(activity, a.inboxURL)
}

func (a *Actor) sendActivityQuiet(activity []byte) error {
	slog.Info("Sending activity to inbox", "inbox", a.inboxURL)
	return a.ap.postToInbox(activity, a.inboxURL)
}

func (ap *ActivityPub) postToInbox(activity []byte, inbox string) error {
	rq, err := http.NewRequest(http.MethodPost, inbox, bytes.NewReader(activity))
	if err != nil {
		slog.Error("Failed to create request for sending activity", "err", err)
		return err
	}

	rq.Header.Set("User-Agent", ap.settings().UserAgent)
	rq.Header.Set("Content-Type", types.ActivityType)
	ap.signer.SignRequest(rq, activity)

	resp, err := ap.httpClient.Do(rq)
	if err != nil {
		slog.Error("Failed to send activity to inbox", "err", err, "inbox", inbox)
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		slog.Warn("Sent activity returned non-OK status", "inbox", inbox, "status", resp.StatusCode)
	}
	return nil
}
