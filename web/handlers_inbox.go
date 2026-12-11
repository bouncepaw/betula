// SPDX-FileCopyrightText: 2025 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2026 Iaroslav Angliuster <https://mysh.dev>
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"io"
	"log/slog"
	"net/http"

	"git.sr.ht/~bouncepaw/betula/pkg/bxerr"
	"git.sr.ht/~bouncepaw/betula/pkg/bxstr"
	apports "git.sr.ht/~bouncepaw/betula/ports/activitypub"
	"git.sr.ht/~bouncepaw/betula/ports/liking"
	"git.sr.ht/~bouncepaw/betula/ports/remarking"
)

// TODO: In a future refactoring, properly move these to services. The logic here is convoluted.
func postInbox(w http.ResponseWriter, rq *http.Request) {
	data, err := io.ReadAll(io.LimitReader(rq.Body, 32*1024*1024)) // Read no more than 32 KiB.
	if err != nil {
		slog.Error("Failed to read inbox body", "err", err, "prefix", string(data))
		http.Error(w, "Failed to read inbox body, input must be less than 32 KiB", http.StatusRequestEntityTooLarge)
		return
	}

	report, err := ctrl.Guesser.Guess(data)
	if err != nil {
		slog.Error("Failed to parse incoming activity", "err", err)
		return
	}
	if report == nil {
		// Ignored
		return
	}

	switch report := report.(type) {
	case apports.CreateNoteReport:
		err = ctrl.SvcRemarking.ReceiveCreateRemark(rq.Context(), remarkingports.EventCreateRemark{
			Bookmark: report.Bookmark,
		})
		if err != nil && !bxerr.Among(err, remarkingports.ErrNotRemark, remarkingports.ErrRemarkOfRemote) {
			slog.Error("Failed to receive remark of our bookmark", "err", err)
			// no return
		}

		if !bxerr.Among(err, remarkingports.ErrNotRemark, remarkingports.ErrRemarkOfRemote) {
			status, err := ctrl.RepoActor.SubscriptionStatus(rq.Context(), report.Bookmark.ActorID)
			if err != nil {
				slog.Error("Failed to get subscription status", "actorID", report.Bookmark.ActorID, "err", err)
				return
			}
			if !status.WeFollowThem() {
				slog.Info("Received bookmark from non-followed, ignoring", "actorID", report.Bookmark.ActorID, "bookmarkID", report.Bookmark.ID)
				return
			}
		}

		slog.Info("Received bookmark", "actorID", report.Bookmark.ActorID, "bookmarkID", report.Bookmark.ID)
		ctrl.RepoRemoteBookmark.InsertRemoteBookmark(report.Bookmark)

		if report.LikesCollection != nil {
			event := likingports.EventLikeCollectionSeen{
				ID:            report.LikesCollection.ID,
				Type:          report.LikesCollection.Type,
				TotalItems:    report.LikesCollection.TotalItems,
				LikedObjectID: report.Bookmark.ID,
				SourceJSON:    data,
			}
			err = ctrl.SvcLiking.ReceiveLikeCollection(rq.Context(), event)
			if err != nil {
				slog.Error("Failed to receive like collection", "err", err)
			}
		}

	case apports.UpdateNoteReport:
		exists, err := ctrl.RepoRemoteBookmark.Exists(report.Bookmark.ID)
		if err != nil {
			slog.Error("Failed to check if bookmark exists", "err", err, "bookmarkID", report.Bookmark.ID)
			return
		}

		if !exists {
			// TODO: maybe store them? If so, check follow status.
			slog.Info("Received update for unknown bookmark, ignoring", "actorID", report.Bookmark.ActorID, "bookmarkID", report.Bookmark.ID)
			return
		}

		slog.Info("Updated remote bookmark", "actorID", report.Bookmark.ActorID, "bookmarkID", report.Bookmark.ID)
		ctrl.RepoRemoteBookmark.UpdateRemoteBookmark(report.Bookmark)

		if report.LikesCollection != nil {
			event := likingports.EventLikeCollectionSeen{
				ID:            report.LikesCollection.ID,
				Type:          report.LikesCollection.Type,
				TotalItems:    report.LikesCollection.TotalItems,
				LikedObjectID: report.Bookmark.ID,
			}
			slog.Info("The update contained a likes collection; handling",
				"event", event)
			event.SourceJSON = data // not including in logs

			err = ctrl.SvcLiking.ReceiveLikeCollection(rq.Context(), event)
			if err != nil {
				slog.Error("Failed to receive like collection", "err", err)
			}
		}

	case apports.DeleteNoteReport:
		err = ctrl.SvcRemarking.ReceiveDeleteRemark(rq.Context(), remarkingports.EventDeleteRemark{
			BookmarkID: report.BookmarkID,
			ActorID:    report.ActorID,
		})
		if err != nil && !bxerr.Among(err, remarkingports.ErrNotRemark, remarkingports.ErrRemarkOfRemote) {
			slog.Error("Failed to receive delete of a remark of our bookmark", "err", err)
			// no return
		}

		if !bxerr.Among(err, remarkingports.ErrNotRemark, remarkingports.ErrRemarkOfRemote) {
			_, err = ctrl.ActivityPub.ActorByID(rq.Context(), report.ActorID, apports.GetActorsOpts{GetPublicKey: true})
			if err != nil {
				slog.Error("Failed to fetch actor", "err", err)
				return
			}
			if signedOK := ctrl.Signer.VerifyRequestSignature(rq, data); !signedOK {
				slog.Error("Failed to verify signature", "actorID", report.ActorID)
				return
			}
		}

		ownerID, err := ctrl.RepoRemoteBookmark.GetActorIDFor(report.BookmarkID)
		if err != nil {
			slog.Error("Failed to find the author of the deleted bookmark",
				"err", err, "bookmarkID", report.BookmarkID)
			return
		}
		if ownerID != report.ActorID {
			slog.Info("Delete of someone else's bookmark, ignoring",
				"actorID", report.ActorID, "bookmarkID", report.BookmarkID, "ownerID", ownerID)
			return
		}

		slog.Info("Deleted remote bookmark", "actorID", report.ActorID, "bookmarkID", report.BookmarkID)
		err = ctrl.RepoRemoteBookmark.Delete(rq.Context(), report.BookmarkID)
		if err != nil {
			slog.Error("Failed to delete remote bookmark", "err", err)
		}

	case apports.UndoAnnounceReport:
		_, err := ctrl.ActivityPub.ActorByID(rq.Context(), report.ActorID, apports.GetActorsOpts{GetPublicKey: true})
		if err != nil {
			slog.Error("Failed to fetch actor", "err", err)
			return
		}
		if signedOK := ctrl.Signer.VerifyRequestSignature(rq, data); !signedOK {
			slog.Error("Failed to verify signature", "actorID", report.ActorID)
			return
		}

		event := remarkingports.EventLegacyUnremark{
			ActorID:    report.ActorID,
			AnnounceID: report.AnnounceID,
			ObjectID:   report.ObjectID,
		}
		if err = ctrl.SvcRemarking.ReceiveLegacyUnremark(rq.Context(), event); err != nil {
			slog.Error("Failed to receive legacy unremark", "err", err, "event", event)
		}

	case apports.AnnounceReport:
		_, err := ctrl.ActivityPub.ActorByID(rq.Context(), report.ActorID, apports.GetActorsOpts{GetPublicKey: true})
		if err != nil {
			slog.Error("Failed to fetch actor", "err", err)
			return
		}
		if signedOK := ctrl.Signer.VerifyRequestSignature(rq, data); !signedOK {
			slog.Error("Failed to verify signature", "actorID", report.ActorID)
			return
		}

		event := remarkingports.EventLegacyRemark{
			ActorID:        report.ActorID,
			AnnounceID:     report.AnnounceID,
			ObjectID:       report.ObjectID,
			SourceActivity: data,
		}
		if err = ctrl.SvcRemarking.ReceiveLegacyRemark(rq.Context(), event); err != nil {
			slog.Error("Failed to receive legacy remark", "err", err, "event", event)
		}

	case apports.UndoFollowReport:
		if report.ObjectID != ctrl.SvcSettings.Current().OurID() {
			slog.Info("Unfollow request for someone else, ignoring", "actorID", report.ActorID, "objectID", report.ObjectID)
			return
		}
		status, err := ctrl.RepoActor.SubscriptionStatus(rq.Context(), report.ActorID)
		if err != nil {
			slog.Error("Failed to get subscription status", "actorID", report.ActorID, "err", err)
			return
		}
		if !status.TheyFollowUs() {
			slog.Info("Unfollow from non-follower, ignoring", "actorID", report.ActorID)
			return
		}
		slog.Info("Follower unfollowed us", "actorID", report.ActorID)
		if err := ctrl.RepoActor.RemoveFollower(rq.Context(), report.ActorID); err != nil {
			slog.Error("Failed to remove follower", "actorID", report.ActorID, "err", err)
			return
		}

	case apports.FollowReport:
		_, err := ctrl.ActivityPub.ActorByID(rq.Context(), report.ActorID, apports.GetActorsOpts{GetPublicKey: true})
		if err != nil {
			slog.Error("Failed to fetch actor", "err", err)
			return
		}
		if signedOK := ctrl.Signer.VerifyRequestSignature(rq, data); !signedOK {
			slog.Error("Failed to verify signature", "actorID", report.ActorID)
			return
		}

		if err := ctrl.SvcFollow.ReceiveFollow(rq.Context(), report); err != nil {
			slog.Error("Failed to receive Follow", "actorID", report.ActorID, "err", err)
		}

	case apports.AcceptReport:
		_, err := ctrl.ActivityPub.ActorByID(rq.Context(), report.ActorID, apports.GetActorsOpts{GetPublicKey: true})
		if err != nil {
			slog.Error("Failed to fetch actor", "err", err)
			return
		}
		if signedOK := ctrl.Signer.VerifyRequestSignature(rq, data); !signedOK {
			slog.Error("Failed to verify signature", "actorID", report.ActorID)
			return
		}

		switch report.Object["type"] {
		case "Follow":
			report := apports.FollowReport{
				ActorID:          bxstr.StringifyAnything(report.Object["actor"]),
				ObjectID:         bxstr.StringifyAnything(report.Object["object"]),
				OriginalActivity: report.Object,
			}
			if err := ctrl.SvcFollow.ReceiveAccept(rq.Context(), report); err != nil {
				slog.Error("Failed to receive Accept{Follow}", "objectID", report.ObjectID, "err", err)
			}
		}

	case apports.RejectReport:
		_, err := ctrl.ActivityPub.ActorByID(rq.Context(), report.ActorID, apports.GetActorsOpts{GetPublicKey: true})
		if err != nil {
			slog.Error("Failed to fetch actor", "err", err)
			return
		}
		if signedOK := ctrl.Signer.VerifyRequestSignature(rq, data); !signedOK {
			slog.Error("Failed to verify signature", "actorID", report.ActorID)
			return
		}

		switch report.Object["type"] {
		case "Follow":
			report := apports.FollowReport{
				ActorID:          bxstr.StringifyAnything(report.Object["actor"]),
				ObjectID:         bxstr.StringifyAnything(report.Object["object"]),
				OriginalActivity: report.Object,
			}
			if err := ctrl.SvcFollow.ReceiveReject(rq.Context(), report); err != nil {
				slog.Error("Failed to receive Reject{Follow}", "objectID", report.ObjectID, "err", err)
			}
		}

	case apports.LikeReport:
		_, err := ctrl.ActivityPub.ActorByID(rq.Context(), report.ActorID, apports.GetActorsOpts{GetPublicKey: true})
		if err != nil {
			slog.Error("Failed to fetch actor", "err", err)
			return
		}
		if signedOK := ctrl.Signer.VerifyRequestSignature(rq, data); !signedOK {
			slog.Error("Failed to verify signature", "actorID", report.ActorID)
			return
		}

		event := likingports.EventLike{
			LikeID:        report.ID,
			ActorID:       report.ActorID,
			LikedObjectID: report.ObjectID,
			Activity:      report.Activity,
		}
		err = ctrl.SvcLiking.ReceiveLike(rq.Context(), event)
		if err != nil {
			event.Activity = nil
			slog.Error("Failed to receive Like",
				"event", event, "err", err, "activity", report.Activity)
			return
		}

	case apports.UndoLikeReport:
		_, err := ctrl.ActivityPub.ActorByID(rq.Context(), report.Object.ActorID, apports.GetActorsOpts{GetPublicKey: true})
		if err != nil {
			slog.Error("Failed to fetch actor", "err", err)
			return
		}
		if signedOK := ctrl.Signer.VerifyRequestSignature(rq, data); !signedOK {
			slog.Error("Failed to verify signature", "actorID", report.Object.ActorID)
			return
		}

		event := likingports.EventUndoLike{
			UndoLikeID: report.ID,
			ActorID:    report.Object.ActorID,
			LikeID:     report.Object.ID,
			Activity:   report.Activity,
		}
		err = ctrl.SvcLiking.ReceiveUndoLike(rq.Context(), event)
		if err != nil {
			event.Activity = nil
			slog.Error("Failed to receive Undo{Like}",
				"event", event, "err", err, "activity", report.Activity)
			return
		}

	default:
		// Not meant to happen
		slog.Error("Invalid report type; this is a bug")
	}
}
