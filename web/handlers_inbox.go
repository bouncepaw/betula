// SPDX-FileCopyrightText: 2025 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2026 Iaroslav Angliuster <https://mysh.dev>
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"

	"git.sr.ht/~bouncepaw/betula/pkg/bxerr"
	"git.sr.ht/~bouncepaw/betula/pkg/bxstr"
	apports "git.sr.ht/~bouncepaw/betula/ports/activitypub"
	followingports "git.sr.ht/~bouncepaw/betula/ports/following"
	"git.sr.ht/~bouncepaw/betula/ports/liking"
	"git.sr.ht/~bouncepaw/betula/ports/remarking"
	remotebookmarksports "git.sr.ht/~bouncepaw/betula/ports/remotebookmarks"
)

// TODO: In a future refactoring, properly move these to services. The logic here is convoluted.
func postInbox(w http.ResponseWriter, rq *http.Request) {
	const limit = 256 * 1024 // 256 KiB
	data, err := io.ReadAll(io.LimitReader(rq.Body, limit+1))
	if err != nil {
		slog.Error("Failed to read inbox body", "err", err, "prefix", string(data))
		http.Error(w, "Failed to read inbox body, input must be less than 256 KiB", http.StatusRequestEntityTooLarge)
		return
	}
	if len(data) > limit {
		slog.Error("Inbox body too large", "limit", limit)
		http.Error(w, "Inbox body too large, input must be less than 256 KiB", http.StatusRequestEntityTooLarge)
		return
	}

	var activity apports.Dict
	if err = json.Unmarshal(data, &activity); err != nil {
		slog.Error("Failed to decode incoming activity", "err", err)
		http.Error(w, "Failed to decode activity", http.StatusBadRequest)
		return
	}

	actorID := apports.ActorID(activity)
	if actorID == "" {
		http.Error(w, "Activity has no actor", http.StatusBadRequest)
		return
	}
	if _, err = ctrl.ActivityPub.ActorByID(rq.Context(), actorID, apports.GetActorsOpts{GetPublicKey: true}); err != nil {
		slog.Error("Failed to fetch actor", "actorID", actorID, "err", err)
		http.Error(w, "Failed to fetch actor", http.StatusBadRequest)
		return
	}
	keyOwner, signedOK := ctrl.Signer.VerifyRequestSignature(rq, data)
	if !signedOK {
		http.Error(w, "Failed to verify signature", http.StatusBadRequest)
		return
	}
	if keyOwner != actorID {
		slog.Error("Activity signed with someone else's key", "actorID", actorID, "keyOwner", keyOwner)
		http.Error(w, "Signature does not belong to the actor", http.StatusBadRequest)
		return
	}

	report, err := ctrl.Guesser.Guess(activity, data)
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

		err = ctrl.SvcRemoteBookmarks.ReceiveCreateBookmark(rq.Context(), remotebookmarksports.EventCreateBookmark{
			Bookmark: report.Bookmark,
		})
		if err != nil {
			slog.Error("Failed to receive remark of our bookmark", "err", err, "bookmark", report.Bookmark)
		}

		if report.LikesCollection != nil {
			err = ctrl.SvcLiking.ReceiveLikeCollection(rq.Context(), likingports.EventLikeCollectionSeen{
				ID:            report.LikesCollection.ID,
				Type:          report.LikesCollection.Type,
				TotalItems:    report.LikesCollection.TotalItems,
				LikedObjectID: report.Bookmark.ID,
				SourceJSON:    data,
			})
			if err != nil {
				slog.Error("Failed to receive like collection", "err", err)
			}
		}

	case apports.UpdateNoteReport:
		err = ctrl.SvcRemarking.ReceiveUpdateRemark(rq.Context(), remarkingports.EventUpdateRemark{
			Bookmark: report.Bookmark,
			ActorID:  report.ActorID,
		})
		if err != nil {
			slog.Error("Failed to receive update of a remark", "err", err)
			// no return
		}

		event := remotebookmarksports.EventUpdateBookmark{
			Bookmark: report.Bookmark,
			ActorID:  report.ActorID,
		}
		err = ctrl.SvcRemoteBookmarks.ReceiveUpdateBookmark(rq.Context(), event)
		if err != nil {
			slog.Error("Failed to receive update of a bookmark", "err", err, "bookmark", report.Bookmark)
			break // Ownership not confirmed; do not touch its likes either.
		}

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

		event := remotebookmarksports.EventDeleteBookmark{
			ActorID:    report.ActorID,
			BookmarkID: report.BookmarkID,
		}
		err = ctrl.SvcRemoteBookmarks.ReceiveDeleteBookmark(rq.Context(), event)
		if err != nil {
			slog.Error("Failed to receive delete of a bookmark", "err", err, "event", event)
		}

	case apports.UndoAnnounceReport:
		event := remarkingports.EventLegacyUnremark{
			ActorID:    report.ActorID,
			AnnounceID: report.AnnounceID,
			ObjectID:   report.ObjectID,
		}
		err = ctrl.SvcRemarking.ReceiveLegacyUnremark(rq.Context(), event)
		if err != nil {
			slog.Error("Failed to receive legacy unremark", "err", err, "event", event)
		}

	case apports.AnnounceReport:
		event := remarkingports.EventLegacyRemark{
			ActorID:        report.ActorID,
			AnnounceID:     report.AnnounceID,
			ObjectID:       report.ObjectID,
			SourceActivity: data,
		}
		err = ctrl.SvcRemarking.ReceiveLegacyRemark(rq.Context(), event)
		if err != nil {
			slog.Error("Failed to receive legacy remark", "err", err, "event", event)
		}

	case apports.UndoFollowReport:
		event := followingports.EventReceiveUndoFollow{
			ActorID:  report.ActorID,
			ObjectID: report.ObjectID,
		}
		err = ctrl.SvcFollowing.ReceiveUndoFollow(rq.Context(), event)
		if err != nil {
			slog.Error("Failed to receive Undo{Follow}", "err", err, "event", event)
		}

	case apports.FollowReport:
		err = ctrl.SvcFollowing.ReceiveFollow(rq.Context(), followingports.EventReceiveFollow{
			ActorID:          report.ActorID,
			ObjectID:         report.ObjectID,
			OriginalActivity: report.OriginalActivity,
		})
		if err != nil {
			slog.Error("Failed to receive Follow", "actorID", report.ActorID, "err", err)
		}

	case apports.AcceptReport:
		switch report.Object["type"] {
		case "Follow":
			event := followingports.EventReceiveAccept{
				ActorID:          bxstr.StringifyAnything(report.Object["actor"]),
				ObjectID:         bxstr.StringifyAnything(report.Object["object"]),
				OriginalActivity: report.Object,
			}
			err = ctrl.SvcFollowing.ReceiveAccept(rq.Context(), event)
			if err != nil {
				slog.Error("Failed to receive Accept{Follow}", "objectID", event.ObjectID, "err", err)
			}
		}

	case apports.RejectReport:
		switch report.Object["type"] {
		case "Follow":
			event := followingports.EventReceiveReject{
				ActorID:          bxstr.StringifyAnything(report.Object["actor"]),
				ObjectID:         bxstr.StringifyAnything(report.Object["object"]),
				OriginalActivity: report.Object,
			}
			err = ctrl.SvcFollowing.ReceiveReject(rq.Context(), event)
			if err != nil {
				slog.Error("Failed to receive Reject{Follow}", "objectID", event.ObjectID, "err", err)
			}
		}

	case apports.LikeReport:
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
