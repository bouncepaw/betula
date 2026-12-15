// SPDX-FileCopyrightText: 2026 Iaroslav Angliuster <https://mysh.dev>
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package remotebookmarkssvc

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strconv"

	apports "git.sr.ht/~bouncepaw/betula/ports/activitypub"
	remotebookmarksports "git.sr.ht/~bouncepaw/betula/ports/remotebookmarks"
	"git.sr.ht/~bouncepaw/betula/types"
)

func (svc *Service) ReceiveDeleteBookmark(
	ctx context.Context,
	event remotebookmarksports.EventDeleteBookmark,
) error {
	ownerID, err := svc.remoteBookmarkRepo.GetActorIDFor(event.BookmarkID)
	if err != nil {
		slog.Error("Failed to find the author of the deleted bookmark",
			"err", err, "bookmarkID", event.BookmarkID)
		return remotebookmarksports.ErrFailedToFetchAuthor
	}
	if ownerID != event.ActorID {
		slog.Info("Delete of someone else's bookmark, ignoring",
			"actorID", event.ActorID, "bookmarkID", event.BookmarkID, "realOwnerID", ownerID)
		return remotebookmarksports.ErrActorMismatch
	}

	slog.Info("Deleted remote bookmark", "actorID", event.ActorID, "bookmarkID", event.BookmarkID)
	err = svc.remoteBookmarkRepo.Delete(ctx, event.BookmarkID, event.ActorID)
	if err != nil {
		slog.Error("Failed to delete remote bookmark", "err", err)
		return remotebookmarksports.ErrFailedToDelete
	}

	return nil
}

func (svc *Service) ReceiveUpdateBookmark(
	ctx context.Context,
	event remotebookmarksports.EventUpdateBookmark,
) error {
	ownerID, err := svc.remoteBookmarkRepo.GetActorIDFor(event.Bookmark.ID)
	if errors.Is(err, sql.ErrNoRows) {
		// TODO: maybe store them? If so, check follow status.
		slog.Info("Received update for unknown bookmark, ignoring",
			"actorID", event.Bookmark.ActorID, "bookmarkID", event.Bookmark.ID)
		return remotebookmarksports.ErrUnknownBookmark
	}
	if err != nil {
		slog.Error("Failed to find the author of the updated bookmark",
			"err", err, "bookmarkID", event.Bookmark.ID)
		return fmt.Errorf("%w: %w", remotebookmarksports.ErrFailedToFetchAuthor, err)
	}
	if ownerID != event.ActorID {
		slog.Info("Update of someone else's bookmark, ignoring",
			"actorID", event.ActorID, "bookmarkID", event.Bookmark.ID, "realOwnerID", ownerID)
		return remotebookmarksports.ErrActorMismatch
	}

	slog.Info("Updated remote bookmark",
		"actorID", event.Bookmark.ActorID, "bookmarkID", event.Bookmark.ID)
	svc.remoteBookmarkRepo.UpdateRemoteBookmark(event.Bookmark)
	return nil
}

func (svc *Service) isRemarkOfOurs(ctx context.Context, b types.RemoteBookmark) bool {
	if !b.IsRemark() {
		return false
	}
	id, err := strconv.Atoi(b.RemarkedID.String)
	if err != nil {
		return false
	}
	_, err = svc.localBookmarkRepo.GetBookmarkByID(ctx, id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		slog.Error("Failed to get the remarked local bookmark",
			"err", err, "localID", id, "remarkID", b.ID)
	}
	return err == nil
}

func (svc *Service) ReceiveCreateBookmark(
	ctx context.Context,
	event remotebookmarksports.EventCreateBookmark,
) error {
	status, err := svc.actorRepo.SubscriptionStatus(ctx, event.Bookmark.ActorID)
	if err != nil {
		slog.Error("Failed to get subscription status",
			"actorID", event.Bookmark.ActorID, "err", err)
		return apports.ErrDB
	}

	// NOTE(bouncepaw): Accept remarks of our bookmarks from anyone.
	// We need them to show text in UI and accept future updates.
	// They are not shown in Timeline btw.
	if !status.WeFollowThem() && !svc.isRemarkOfOurs(ctx, event.Bookmark) {
		slog.Info("Received bookmark from non-followed, ignoring",
			"actorID", event.Bookmark.ActorID, "bookmarkID", event.Bookmark.ID)
		return apports.ErrMisaddressed
	}

	slog.Info("Received bookmark",
		"actorID", event.Bookmark.ActorID, "bookmarkID", event.Bookmark.ID)
	svc.remoteBookmarkRepo.InsertRemoteBookmark(event.Bookmark)
	return nil
}
