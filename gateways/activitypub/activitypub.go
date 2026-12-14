// SPDX-FileCopyrightText: 2026 Danila Gorelko
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

// Package apgw provides the ActivityPub gateway.
package apgw

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"git.sr.ht/~bouncepaw/betula/pkg/bxstr"
	apports "git.sr.ht/~bouncepaw/betula/ports/activitypub"
	settingsports "git.sr.ht/~bouncepaw/betula/ports/settings"
	"git.sr.ht/~bouncepaw/betula/types"
)

type ActivityPub struct {
	actorRepo          apports.ActorRepository
	remoteBookmarkRepo apports.RemoteBookmarkRepository
	noteParser         apports.NoteParser
	settings           func() settingsports.Snapshot
	signer             apports.Signer

	logger     *slog.Logger
	httpClient *http.Client
}

var _ apports.ActivityPub = &ActivityPub{}

func NewActivityPub(
	actorRepo apports.ActorRepository,
	remoteBookmarkRepo apports.RemoteBookmarkRepository,
	noteParser apports.NoteParser,
	settings func() settingsports.Snapshot,
	signer apports.Signer,
) *ActivityPub {
	return &ActivityPub{
		actorRepo:          actorRepo,
		remoteBookmarkRepo: remoteBookmarkRepo,
		noteParser:         noteParser,
		settings:           settings,
		signer:             signer,

		logger: slog.Default(),
		httpClient: &http.Client{
			Timeout: time.Second * 5,
		},
	}
}

func (ap *ActivityPub) BroadcastToFollowers(
	ctx context.Context,
	activity []byte,
) error {
	followers, err := ap.actorRepo.GetFollowers(ctx)
	if err != nil {
		return err
	}
	ap.logger.Info("Broadcasting to followers",
		"count", len(followers), "activity", string(activity))

	var (
		wg        sync.WaitGroup
		succSends atomic.Int32
		sema      = make(chan struct{}, 10)
	)
	for i, follower := range followers {
		wg.Add(1)
		go func() {
			sema <- struct{}{}
			defer wg.Done()
			defer func() { <-sema }()

			actor := ap.newActor(follower)
			err := actor.sendActivityQuiet(activity)
			if err != nil {
				slog.Error("Failed to send activity to follower",
					"err", err, "i", i, "follower", follower)
				return
			}
			succSends.Add(1)
		}()
	}
	wg.Wait()

	ap.logger.Info("Broadcasted to followers",
		"success", succSends.Load(), "total", len(followers))
	return nil
}

func (ap *ActivityPub) AuthorOfRemoteBookmark(remoteBookmarkID string) (apports.Actor, error) {
	actorID, err := ap.remoteBookmarkRepo.GetActorIDFor(remoteBookmarkID)
	if err != nil {
		return nil, err
	}

	return ap.ActorByID(context.Background(), actorID, apports.GetActorsOpts{
		GetPublicKey: true,
	})
}

func (ap *ActivityPub) KnowsRemoteBookmark(remoteBookmarkID string) (bool, error) {
	if !bxstr.IsValidURL(remoteBookmarkID) {
		return false, fmt.Errorf("not url, thus not remote bookmark id: %s", remoteBookmarkID)
	}

	return ap.remoteBookmarkRepo.Exists(remoteBookmarkID)
}

func (ap *ActivityPub) LocalBookmarkIDFromActivityPubID(id string) (int, error) {
	siteURL := ap.settings().SiteURL
	site, err := url.Parse(siteURL)
	if err != nil {
		return 0, fmt.Errorf("failed to parse our address %s: %w", siteURL, err)
	}
	u, err := url.Parse(id)
	if err != nil || u.Scheme != site.Scheme || u.Host != site.Host {
		return 0, fmt.Errorf("url %s is not on our address %s: %w", id, siteURL, apports.ErrNotLocal)
	}

	rest, ok := strings.CutPrefix(u.Path, strings.TrimSuffix(site.Path, "/")+"/")
	if !ok || u.RawQuery != "" || u.Fragment != "" {
		return 0, fmt.Errorf("url %s is not a bookmark of ours", id)
	}
	bookmarkID, err := strconv.Atoi(rest)
	if err != nil || bookmarkID <= 0 {
		return 0, fmt.Errorf("url %s is not a bookmark of ours", id)
	}
	return bookmarkID, nil
}

func (ap *ActivityPub) ActorByID(
	ctx context.Context,
	actorID string,
	opts apports.GetActorsOpts,
) (apports.Actor, error) {
	actorDTO, err := ap.actorRepo.GetActorByID(ctx, actorID, opts)
	if err == nil {
		return ap.newActor(actorDTO), nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	actorDTO, err = ap.dereferenceActorID(actorID)
	if err != nil {
		return nil, err
	}

	err = ap.actorRepo.StoreActor(ctx, actorDTO)
	if err != nil {
		return nil, err
	}

	return ap.newActor(actorDTO), nil
}

func (ap *ActivityPub) RefetchAllActors(ctx context.Context) error {
	actorIDs, err := ap.actorRepo.AllActorIDs(ctx)
	if err != nil {
		return err
	}
	ap.logger.Info("Refetching all actors...", "count", len(actorIDs))
	errCh := make(chan error, len(actorIDs))
	wg := sync.WaitGroup{}
	for _, actorID := range actorIDs {
		wg.Go(func() {
			actorDTO, derefErr := ap.dereferenceActorID(actorID)
			if derefErr != nil {
				ap.logger.Warn("Failed to dereference actor", "id", actorID, "err", derefErr)
				errCh <- derefErr
				return
			}
			repoErr := ap.actorRepo.StoreActor(ctx, actorDTO)
			if repoErr != nil {
				ap.logger.Warn("Failed to store actor after dereferencing", "id", actorID, "err", repoErr)
				errCh <- repoErr
				return
			}
			ap.logger.Info("Refetched actor", "actor", actorDTO)
		})
	}
	wg.Wait()
	close(errCh)
	for e := range errCh {
		err = errors.Join(err, e)
	}
	ap.logger.Info("Done refetching", "count", len(actorIDs), "err", err)
	return err
}

func (ap *ActivityPub) Deref(ctx context.Context, id string) (apports.Dict, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, id, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", ap.settings().UserAgent)
	req.Header.Set("Accept", types.OtherActivityType)
	req.Header.Add("Accept", types.ActivityType)

	ap.signer.SignRequest(req, nil)
	resp, err := ap.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var object apports.Dict
	if err := json.NewDecoder(io.LimitReader(resp.Body, 128_000)).Decode(&object); err != nil {
		return nil, err
	}
	return object, nil
}

func (ap *ActivityPub) DerefRemoteBookmark(ctx context.Context, id string) (types.RemoteBookmark, error) {
	object, err := ap.Deref(ctx, id)
	if err != nil {
		return types.RemoteBookmark{}, err
	}

	bookmark, err := ap.noteParser.BookmarkFromNote(object)
	if err != nil {
		return types.RemoteBookmark{}, err
	}
	return *bookmark, nil
}
