// SPDX-FileCopyrightText: 2026 Danila Gorelko
// SPDX-FileCopyrightText: 2026 Iaroslav Angliuster <https://mysh.dev>
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package apgw

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"git.sr.ht/~bouncepaw/betula/pkg/bxstr"
	"git.sr.ht/~bouncepaw/betula/types"
)

func (ap *ActivityPub) dereferenceActorID(actorID string) (types.Actor, error) {
	req, err := http.NewRequest(http.MethodGet, actorID, nil)
	if err != nil {
		return types.Actor{}, fmt.Errorf("failed to request actor: %w", err)
	}
	req.Header.Set("Accept", types.ActivityType)
	ap.signer.SignRequest(req, nil)

	resp, err := ap.httpClient.Do(req)
	if err != nil {
		return types.Actor{}, fmt.Errorf("failed to request actor: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return types.Actor{}, fmt.Errorf("failed to request actor: status %d", resp.StatusCode)
	}

	const maxActorSize = 1 << 20 // 1 MiB
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxActorSize+1))
	if err != nil {
		return types.Actor{}, fmt.Errorf("failed to request actor: %w", err)
	}
	if len(data) > maxActorSize {
		return types.Actor{}, fmt.Errorf("failed to request actor: response exceeds %d bytes", maxActorSize)
	}

	var a types.Actor
	if err = json.Unmarshal(data, &a); err != nil {
		return types.Actor{}, fmt.Errorf("failed to request actor: %w", err)
	}

	switch {
	case a.ID != actorID:
		return types.Actor{}, fmt.Errorf("actor fetched from %s has id %s", actorID, a.ID)
	case a.PublicKey.Owner != a.ID:
		return types.Actor{}, fmt.Errorf("key of actor %s is owned by %s", a.ID, a.PublicKey.Owner)
	case !bxstr.SameHost(a.PublicKey.ID, a.ID):
		return types.Actor{}, fmt.Errorf("key %s of actor %s is on another host", a.PublicKey.ID, a.ID)
	}

	a.Domain = bxstr.MustParseURL(actorID).Host
	if !a.Valid() {
		ap.logger.Error("Invalid actor dereferenced",
			"actorID", actorID, "actor", a)
		return types.Actor{}, fmt.Errorf("actor %s invalid", a.ID)
	}
	if a.DisplayedName == "" {
		a.DisplayedName = a.PreferredUsername
	}
	return a, nil
}
