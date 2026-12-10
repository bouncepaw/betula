// SPDX-FileCopyrightText: 2023 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2024 Danila Gorelko
// SPDX-FileCopyrightText: 2024 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2026 Danila Gorelko
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

// Package bookmarkssvc saves, edits and deletes local bookmarks and federates the changes.
package bookmarkssvc

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	apports "git.sr.ht/~bouncepaw/betula/ports/activitypub"
	bookmarksports "git.sr.ht/~bouncepaw/betula/ports/bookmarks"
	settingsports "git.sr.ht/~bouncepaw/betula/ports/settings"
	"git.sr.ht/~bouncepaw/betula/types"
)

type Service struct {
	repo        bookmarksports.Repository
	asm         apports.Assembly
	activityPub apports.ActivityPub
	settings    func() settingsports.Snapshot
}

var _ bookmarksports.Service = &Service{}

func New(
	repo bookmarksports.Repository,
	asm apports.Assembly,
	activityPub apports.ActivityPub,
	settings func() settingsports.Snapshot,
) *Service {
	return &Service{
		repo:        repo,
		asm:         asm,
		activityPub: activityPub,
		settings:    settings,
	}
}

type federation int

const (
	federateNothing federation = iota
	federateCreate
	federateUpdate
	federateDelete
)

func federationFor(wasPublic, isPublic bool) federation {
	switch {
	// The bookmark remains private.
	case !wasPublic && !isPublic:
		return federateNothing
	// The bookmark was hidden by the author. Let's broadcast Delete.
	case wasPublic && !isPublic:
		return federateDelete
	// The bookmark was unpublic, but became public. Let's broadcast Create.
	case !wasPublic && isPublic:
		return federateCreate
	// The bookmark remains public
	default:
		return federateUpdate
	}
}

func (svc *Service) Save(ctx context.Context, bookmark types.Bookmark) (int64, error) {
	id, err := svc.repo.InsertBookmark(ctx, bookmark)
	if err != nil {
		return 0, fmt.Errorf("failed to insert bookmark: %w", err)
	}
	bookmark.ID = int(id)

	svc.federate(ctx, federationFor(false, bookmark.Visibility == types.Public), bookmark)
	return id, nil
}

func (svc *Service) Edit(ctx context.Context, bookmark types.Bookmark) error {
	old, err := svc.repo.GetBookmarkByID(ctx, bookmark.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return bookmarksports.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("failed to get bookmark %d: %w", bookmark.ID, err)
	}

	if err := svc.repo.EditBookmark(ctx, bookmark); err != nil {
		return fmt.Errorf("failed to edit bookmark %d: %w", bookmark.ID, err)
	}

	svc.federate(ctx, federationFor(old.Visibility == types.Public, bookmark.Visibility == types.Public), bookmark)
	return nil
}

func (svc *Service) Delete(ctx context.Context, id int) error {
	bookmark, err := svc.repo.GetBookmarkByID(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return bookmarksports.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("failed to get bookmark %d: %w", id, err)
	}

	if err := svc.repo.DeleteBookmark(ctx, id); err != nil {
		return fmt.Errorf("failed to delete bookmark %d: %w", id, err)
	}

	svc.federate(ctx, federationFor(bookmark.Visibility == types.Public, false), bookmark)
	return nil
}

// federate broadcasts the change to followers in the background.
func (svc *Service) federate(ctx context.Context, what federation, bookmark types.Bookmark) {
	if what == federateNothing || !svc.settings().FederationEnabled {
		return
	}
	go func() {
		if err := svc.broadcast(context.WithoutCancel(ctx), what, bookmark); err != nil {
			slog.Error("Failed to federate bookmark", "bookmarkID", bookmark.ID, "err", err)
		}
	}()
}

func (svc *Service) broadcast(ctx context.Context, what federation, bookmark types.Bookmark) error {
	var (
		activity json.RawMessage
		err      error
	)
	switch what {
	case federateCreate:
		bookmark.CreationTime = time.Now().UTC().Format(types.TimeLayout) // It shall match the one generated in DB
		activity, err = svc.asm.CreateNote(bookmark)
	case federateUpdate:
		activity, err = svc.asm.UpdateNote(bookmark)
	case federateDelete:
		activity, err = svc.asm.DeleteNote(bookmark.ID)
	case federateNothing:
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to create activity: %w", err)
	}
	return svc.activityPub.BroadcastToFollowers(ctx, activity)
}
