// SPDX-FileCopyrightText: 2025 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package fedisearchports

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"

	apports "git.sr.ht/~bouncepaw/betula/ports/activitypub"
	"git.sr.ht/~bouncepaw/betula/types"
)

var (
	ErrUnsupportedVersion = fmt.Errorf("unsupported version")
	ErrWrongTo            = fmt.Errorf("field to does not match")
	ErrNotMutual          = fmt.Errorf("not mutual")
)

type (
	Request struct {
		Version string `json:"version"`
		Query   string `json:"query"`
		Limit   int    `json:"limit"`
		Offset  int    `json:"offset"`
		From    string `json:"from"`
		To      string `json:"to"`
	}

	Response struct {
		MoreAvailable int            `json:"more_available"`
		Bookmarks     []apports.Dict `json:"bookmarks"`
	}

	// State is the current state of a federated search request from
	// betulist's point of view.
	State struct {
		Query string
		// Seen maps actors to number of bookmarks already seen.
		// When requesting more bookmarks, these values become
		// values of the "offset" field.
		Seen map[string]int

		// Expected maps actors to number of bookmarks expected
		// to be possible to request. These values come from
		// the "moreAvailable" field.
		Expected map[string]int

		// Unseen lists actor that have not been
		// requested for bookmarks yet, so it's unknown how many
		// do they have.
		Unseen []string
	}

	ActorRepository interface {
		GetMutuals(context.Context) ([]types.Actor, error)
		SubscriptionStatus(ctx context.Context, id string) (types.SubscriptionRelation, error)
	}

	Gateway interface {
		// Query sends the signed request to the Betula of req.To.
		Query(ctx context.Context, req Request) (Response, error)
	}

	Service interface {
		// StateFromFormParams fetches fields with serialized state
		// and constructs it from them.
		StateFromFormParams(ctx context.Context, params url.Values) (*State, error)
		// FetchPage asks mutuals for the next page of results.
		FetchPage(ctx context.Context, s *State) ([]types.RenderedRemoteBookmark, *State, error)
		// ParseAPIRequest parses a request from another Betula and checks
		// that we may answer it.
		ParseAPIRequest(ctx context.Context, data []byte) (*Request, error)
	}
)

func (s *State) SeenSerialized() string {
	var bytes, err = json.Marshal(s.Seen)
	if err != nil {
		slog.Error("Error serializing seen", "err", err)
		return ""
	}
	return string(bytes)
}

func (s *State) UnseenSerialized() string {
	var bytes, err = json.Marshal(s.Unseen)
	if err != nil {
		slog.Error("Error serializing unseen", "err", err)
		return ""
	}
	return string(bytes)
}

func (s *State) ExpectedSerialized() string {
	var bytes, err = json.Marshal(s.Expected)
	if err != nil {
		slog.Error("Error serializing expected", "err", err)
		return ""
	}
	return string(bytes)
}

func (s *State) NextPageExpected() bool {
	return len(s.Expected) > 0
}
