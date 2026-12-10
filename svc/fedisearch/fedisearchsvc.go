// SPDX-FileCopyrightText: 2025 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2026 Iaroslav Angliuster <https://mysh.dev>
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package fedisearchsvc

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"math"
	"math/rand"
	"net/url"
	"slices"
	"sync"
	"time"

	apports "git.sr.ht/~bouncepaw/betula/ports/activitypub"
	fedisearchports "git.sr.ht/~bouncepaw/betula/ports/fedisearch"
	remotebookmarksports "git.sr.ht/~bouncepaw/betula/ports/remotebookmarks"
	settingsports "git.sr.ht/~bouncepaw/betula/ports/settings"
	"git.sr.ht/~bouncepaw/betula/types"
)

type Service struct {
	actorRepo  fedisearchports.ActorRepository
	gateway    fedisearchports.Gateway
	noteParser apports.NoteParser
	renderer   remotebookmarksports.Service
	settings   func() settingsports.Snapshot
}

var _ fedisearchports.Service = &Service{}

func New(
	actorRepo fedisearchports.ActorRepository,
	gateway fedisearchports.Gateway,
	noteParser apports.NoteParser,
	renderer remotebookmarksports.Service,
	settings func() settingsports.Snapshot,
) *Service {
	return &Service{
		actorRepo:  actorRepo,
		gateway:    gateway,
		noteParser: noteParser,
		renderer:   renderer,
		settings:   settings,
	}
}

func (svc *Service) ourID() string {
	var s = svc.settings()
	return s.SiteURL + "/@" + s.AdminUsername
}

func (svc *Service) StateFromFormParams(ctx context.Context, params url.Values) (*fedisearchports.State, error) {
	var (
		s = fedisearchports.State{
			Query:    params.Get("query"),
			Seen:     make(map[string]int),
			Unseen:   make([]string, 0),
			Expected: make(map[string]int),
		}
		seenJSON     = []byte(params.Get("seen"))
		unseenJSON   = []byte(params.Get("unseen"))
		expectedJSON = []byte(params.Get("expected"))
		err          error
	)
	if len(seenJSON) > 0 {
		err = errors.Join(json.Unmarshal(seenJSON, &s.Seen))
	}
	if len(unseenJSON) > 0 {
		err = errors.Join(json.Unmarshal(unseenJSON, &s.Unseen))
	}
	if len(expectedJSON) > 0 {
		err = errors.Join(json.Unmarshal(expectedJSON, &s.Expected))
	}
	if err != nil {
		return nil, err
	}

	// First page:
	if len(seenJSON) == 0 && len(unseenJSON) == 0 && len(expectedJSON) == 0 {
		mutuals, err := svc.actorRepo.GetMutuals(ctx)
		if err != nil {
			return nil, err
		}
		for _, m := range mutuals {
			s.Unseen = append(s.Unseen, m.ID)
		}
	}
	return &s, nil
}

// requestsToMake returns a list of requests to make.
// It arranges the requests in such a way that about
// 65 bookmarks are expected to be received.
func requestsToMake(s *fedisearchports.State, ourID string, random *rand.Rand) []fedisearchports.Request {
	var (
		choice   = Choice{}
		requests []fedisearchports.Request
	)
	choice.fillFor(maps.Clone(s.Expected), slices.Clone(s.Unseen), random)

	for actorID, limit := range choice {
		requests = append(requests, fedisearchports.Request{
			Version: "v1",
			Query:   s.Query,
			Limit:   limit,
			Offset:  s.Seen[actorID],
			From:    ourID,
			To:      actorID,
		})
	}
	return requests
}

func (svc *Service) FetchPage(
	ctx context.Context,
	s *fedisearchports.State,
) ([]types.RenderedRemoteBookmark, *fedisearchports.State, error) {
	var newState = &fedisearchports.State{
		Query:    s.Query,
		Seen:     maps.Clone(s.Seen),
		Expected: map[string]int{},
		Unseen:   slices.Clone(s.Unseen),
	}

	var mutex sync.Mutex
	var requestedActors []string
	var bookmarks []types.RemoteBookmark

	var reqs = requestsToMake(s, svc.ourID(), rand.New(rand.NewSource(time.Now().Unix())))
	slog.Info("Making federated search requests",
		"len(reqs)", len(reqs), "query", s.Query)

	var wg sync.WaitGroup
	wg.Add(len(reqs))

	for i, req := range reqs {
		requestedActors = append(requestedActors, req.To)
		go func() {
			defer wg.Done()
			var ok = svc.doRequest(ctx, i, req, newState, &bookmarks, &mutex)
			if !ok {
				mutex.Lock()
				delete(newState.Expected, req.To)
				mutex.Unlock()
			}
		}()
	}

	wg.Wait()

	newState.Unseen = slices.DeleteFunc(newState.Unseen, func(s string) bool {
		return slices.Contains(requestedActors, s)
	})
	rendered, _ := svc.renderer.Render(ctx, bookmarks)
	return rendered, newState, nil
}

func (svc *Service) doRequest(ctx context.Context, i int, req fedisearchports.Request,
	newState *fedisearchports.State, bookmarks *[]types.RemoteBookmark,
	mutex *sync.Mutex) (ok bool) {
	var resp, err = svc.gateway.Query(ctx, req)
	if err != nil {
		slog.Error("Failed to fetch bookmarks",
			"err", err, "to", req.To)
		return false
	}

	var foundBookmarks []types.RemoteBookmark
	for _, bookmark := range resp.Bookmarks {
		bm, err := svc.noteParser.BookmarkFromNote(bookmark)
		if err != nil {
			slog.Error("Failed to unmarshal bookmark", "err", err, "bookmark", bm, "i", i)
			continue
		}
		foundBookmarks = append(foundBookmarks, *bm)
	}

	mutex.Lock()
	if resp.MoreAvailable > 0 {
		newState.Expected[req.To] = resp.MoreAvailable
	}
	newState.Seen[req.To] = newState.Seen[req.To] + len(foundBookmarks)
	*bookmarks = append(*bookmarks, foundBookmarks...)
	mutex.Unlock()

	return true
}

func (svc *Service) ParseAPIRequest(ctx context.Context, data []byte) (*fedisearchports.Request, error) {
	var req fedisearchports.Request
	var err = json.Unmarshal(data, &req)
	if err != nil {
		return nil, err
	}

	status, err := svc.actorRepo.SubscriptionStatus(ctx, req.From)
	if err != nil {
		return nil, err
	}

	switch {
	case req.Version != "v1":
		return nil, fedisearchports.ErrUnsupportedVersion
	case req.To != svc.ourID():
		return nil, fedisearchports.ErrWrongTo
	case status != types.SubscriptionMutual:
		return nil, fedisearchports.ErrNotMutual
	}

	return &req, nil
}

type Choice map[string]int

func (choice Choice) fillFor(expected map[string]int, unseen []string, random *rand.Rand) {
	for choice.sum() < 65 {
		if len(unseen) > 0 {
			var (
				unfilledSlots = float64(65.0 - choice.sum())
				r             = int(math.Ceil(unfilledSlots / 5))
				picking       = min(r, len(unseen))
			)

			random.Shuffle(len(unseen), func(i, j int) {
				unseen[i], unseen[j] = unseen[j], unseen[i]
			})
			for i, actor := range unseen {
				if i == picking {
					break
				}

				choice.increaseLimit(actor, 5)
			}
		}

		if len(unseen) == 0 && len(expected) == 0 {
			return
		}

		var (
			unfilledSlots = float64(65.0 - choice.sum())
			r             = int(math.Ceil(unfilledSlots / 5))
			picking       = min(r, len(expected))
			keys          = slices.Collect(maps.Keys(expected))
		)

		random.Shuffle(len(expected), func(i, j int) {
			keys[i], keys[j] = keys[j], keys[i]
		})
		for i, actor := range keys {
			if i == picking {
				break
			}

			if expected[actor] <= 0 {
				delete(expected, actor)
				continue
			}

			var a = min(5, expected[actor])
			choice.increaseLimit(actor, a)
			if expected[actor] == a {
				delete(expected, actor)
			} else {
				expected[actor] = expected[actor] - a
			}
		}
	}
}

func (choice Choice) sum() int {
	var sum = 0
	for _, v := range choice {
		sum += v
	}
	return sum
}

func (choice Choice) increaseLimit(actorID string, limit int) {
	choice[actorID] = choice[actorID] + limit
}
