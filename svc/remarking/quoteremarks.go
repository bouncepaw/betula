// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package remarkingsvc

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	remarkingports "git.sr.ht/~bouncepaw/betula/ports/remarking"
	remotebookmarksports "git.sr.ht/~bouncepaw/betula/ports/remotebookmarks"
	"git.sr.ht/~bouncepaw/betula/types"
	notiftypes "git.sr.ht/~bouncepaw/betula/types/notif"
)

func (svc *Service) BroadcastCreateRemark(ctx context.Context, bookmark types.Bookmark) error {
	switch {
	case !svc.settings().FederationEnabled:
		return nil
	case bookmark.Visibility != types.Public:
		return nil
	case bookmark.RemarkedID == nil:
		return fmt.Errorf("bookmark %d. of %q is not a remark", bookmark.ID, bookmark.URL)
	}

	activity, err := svc.assembly.CreateNote(bookmark)
	if err != nil {
		return fmt.Errorf("failed to create remark Note: %w", err)
	}

	err = svc.activityPub.BroadcastToFollowers(ctx, activity)
	if err != nil {
		return fmt.Errorf("failed to broadcast remark Note: %w", err)
	}

	origActor, err := svc.activityPub.AuthorOfRemoteBookmark(*bookmark.RemarkedID)
	if err != nil {
		return fmt.Errorf("failed to determine author of remote bookmark: %w", err)
	}

	status, err := svc.actorRepo.SubscriptionStatus(ctx, origActor.ID())
	if err != nil {
		return fmt.Errorf("failed to get subscription status of original bookmark author: %w", err)
	}

	if status.TheyFollowUs() {
		// Already sent above.
		return nil
	}

	err = origActor.SendSerializedActivity(activity)
	if err != nil {
		return fmt.Errorf("failed to broadcast remark Note to original bookmark author: %w", err)
	}

	return nil
}

func (svc *Service) ReceiveCreateRemark(
	ctx context.Context,
	event remarkingports.EventCreateRemark,
) error {
	if !event.Bookmark.RemarkedID.Valid {
		return fmt.Errorf(
			"failed to receive create remark %s: %w",
			event.Bookmark.ID,
			remarkingports.ErrNotRemark,
		)
	}

	id, err := strconv.Atoi(event.Bookmark.RemarkedID.String)
	if err != nil {
		return remarkingports.ErrRemarkOfRemote
	}

	return svc.saveRemark(ctx, id, event.Bookmark)
}

// saveRemark records the remark of our bookmark with the given id and notifies about it.
func (svc *Service) saveRemark(ctx context.Context, id int, remark types.RemoteBookmark) error {
	t, err := time.Parse(types.TimeLayout, remark.PublishedAt)
	if err != nil {
		return fmt.Errorf("failed to parse published at %s: %w", remark.PublishedAt, err)
	}

	err = svc.remarkRepo.SaveRemark(ctx, id, types.RemarkInfo{
		Timestamp: t,
		URL:       remark.ID,
		Name:      remark.ActorID,
	})
	if err != nil {
		return fmt.Errorf("failed to save remark: %w", err)
	}

	err = svc.notifRepo.Store(ctx, notiftypes.KindRemark, notiftypes.RemarkPayload{
		ActorID:         remark.ActorID,
		BookmarkID:      id,
		RemarkURL:       remark.RepresentationURL(),
		Source:          remark.Source,
		SourceType:      remark.SourceType,
		DescriptionHTML: remark.DescriptionHTML, // TODO: add to legacy remarks
	})
	if err != nil {
		return fmt.Errorf("failed to store remark notification: %w", err)
	}

	return nil
}

func (svc *Service) ReceiveUpdateRemark(
	ctx context.Context,
	event remarkingports.EventUpdateRemark,
) error {
	// TODO: Support updates that turn a remark into a non-remark.
	old, found := svc.remoteBookmarksRepo.GetRemoteBookmarkByID(event.Bookmark.ID)
	switch {
	case !found:
		return nil
	case old.ActorID != event.ActorID:
		return fmt.Errorf(
			"failed to receive update remark %s by %s owned by %s: %w",
			old.ID, event.ActorID, old.ActorID, remotebookmarksports.ErrActorMismatch,
		)
	case old.RemarkedID == event.Bookmark.RemarkedID:
		return nil
	}

	slog.Info("Remote bookmark changed what it remarks",
		"actorID", event.ActorID, "bookmarkID", old.ID,
		"oldRemarkedID", old.RemarkedID.String, "newRemarkedID", event.Bookmark.RemarkedID.String)

	// NOTE(bouncepaw):
	// Sharkey lets users change the quoted post in an edit.
	// Mastodon applies such changes when receiving them.
	// Following Mastodon here (sans the stamp validation for now).
	// Why would Sharkey allow such a thing? Cruel.
	if oldID, ok := localRemarkedID(old); ok {
		if err := svc.remarkRepo.DeleteRemark(ctx, oldID, old.ID, event.ActorID); err != nil {
			return fmt.Errorf("failed to delete the remark of the previous target: %w", err)
		}
	}
	if newID, ok := localRemarkedID(event.Bookmark); ok {
		if err := svc.saveRemark(ctx, newID, event.Bookmark); err != nil {
			return fmt.Errorf("failed to save the remark of the new target: %w", err)
		}
	}
	return nil
	// Remark text changes are handled by the remote bookmark svc.
}

// localRemarkedID returns the id of our bookmark the given bookmark remarks, if it does.
func localRemarkedID(b types.RemoteBookmark) (int, bool) {
	if !b.RemarkedID.Valid {
		return 0, false
	}
	id, err := strconv.Atoi(b.RemarkedID.String)
	return id, err == nil
}

func (svc *Service) ReceiveDeleteRemark(
	ctx context.Context,
	event remarkingports.EventDeleteRemark,
) error {
	bm, found := svc.remoteBookmarksRepo.GetRemoteBookmarkByID(event.BookmarkID)
	if !found {
		// Whatever, brother.
		return nil
	}

	if !bm.RemarkedID.Valid {
		return fmt.Errorf(
			"failed to receive delete remark %s: %w",
			bm.ID,
			remarkingports.ErrNotRemark,
		)
	}

	id, err := strconv.Atoi(bm.RemarkedID.String)
	if err != nil {
		return remarkingports.ErrRemarkOfRemote
	}

	return svc.remarkRepo.DeleteRemark(ctx, id, bm.ID, event.ActorID)
}
