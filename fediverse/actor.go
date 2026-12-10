// SPDX-FileCopyrightText: 2024 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2026 Danila Gorelko
// SPDX-FileCopyrightText: 2026 Iaroslav Angliuster <https://mysh.dev>
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package fediverse

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"git.sr.ht/~bouncepaw/betula/pkg/bxstr"
	apports "git.sr.ht/~bouncepaw/betula/ports/activitypub"
	signingshim "git.sr.ht/~bouncepaw/betula/svc/activitypub/signing/legacyshim"
	"git.sr.ht/~bouncepaw/betula/types"
)

const maxActorDocumentSize = 1 << 20 // 1 MiB

// RequestActorByNickname returns actor by string like @bouncepaw@links.bouncepaw.com or bouncepaw@links.bouncepaw.com. The returned value might be from the cache and perhaps stale.
func RequestActorByNickname(nickname string) (*types.Actor, error) {
	user, host, ok := strings.Cut(strings.TrimPrefix(nickname, "@"), "@")
	if !ok {
		return nil, fmt.Errorf("bad username: %s", nickname)
	}

	// get cached if possible
	a, err := actorRepo.ActorByAcct(context.Background(), user, host)
	if err == nil {
		return &a, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	// find id
	id, err := requestIdByWebFingerAcct(user, host)
	if err == nil && id == "" {
		return nil, fmt.Errorf("user not found 404: %s", nickname)
	}
	if err != nil {
		return nil, err
	}

	// make network request
	actor, err := dereferenceActorID(id)
	if err != nil {
		return nil, fmt.Errorf("while fetching actor %s: %w", id, err)
	}

	return actor, nil
}

// RequestActorByID fetches the actor activity on the specified address. The returned value might be from the cache and perhaps stale.
//
// Deprecated: use apports.ActivityPub.
func RequestActorByID(actorID string) (*types.Actor, error) {
	// get cached if possible
	a, err := actorRepo.GetActorByID(context.Background(), actorID, apports.GetActorsOpts{GetPublicKey: true})
	if err == nil {
		return &a, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	// make network request
	actor, err := dereferenceActorID(actorID)
	if err != nil {
		return nil, fmt.Errorf("while fetching actor %s: %w", actorID, err)
	}

	return actor, nil
}

func dereferenceActorID(actorID string) (*types.Actor, error) {
	req, err := http.NewRequest(http.MethodGet, actorID, nil)
	if err != nil {
		return nil, fmt.Errorf("requesting actor: %w", err)
	}
	req.Header.Set("Accept", types.ActivityType)
	signingshim.SignRequest(req, nil)

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("requesting actor: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("requesting actor: status not 200, id est %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxActorDocumentSize+1))
	if err != nil {
		return nil, fmt.Errorf("requesting actor: %w", err)
	}
	if len(data) > maxActorDocumentSize {
		return nil, errors.New("requesting actor: response body too large")
	}

	var a types.Actor
	if err = json.Unmarshal(data, &a); err != nil {
		return nil, fmt.Errorf("requesting actor: %w", err)
	}

	a.Domain = bxstr.MustParseURL(actorID).Host
	if !a.Valid() {
		fmt.Println(a)
		return nil, errors.New("actor invalid")
	}
	if a.DisplayedName == "" {
		a.DisplayedName = a.PreferredUsername
	}
	if err := actorRepo.StoreActor(context.Background(), a); err != nil {
		return nil, fmt.Errorf("storing actor %s: %w", actorID, err)
	}
	return &a, nil
}

func RequestActorInboxByID(actorID string) string {
	actor, err := RequestActorByID(actorID)
	if err != nil {
		slog.Error("Failed to request actor inbox", "actorID", actorID, "err", err)
		return ""
	}
	return actor.Inbox
}
