// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package followingports

import (
	"context"

	apports "git.sr.ht/~bouncepaw/betula/ports/activitypub"
)

type (
	Service interface {
		// Follow follows the actor with this nickname and returns its resolved
		// acct. The nickname might also be a URL.
		Follow(ctx context.Context, nickname string) (acct string, err error)
		// Unfollow unfollows the actor wtih this nickname. Must not be a URL.
		Unfollow(ctx context.Context, nickname string) error

		ReceiveFollow(context.Context, EventReceiveFollow) error
		ReceiveAccept(context.Context, EventReceiveAccept) error
		ReceiveReject(context.Context, EventReceiveReject) error
		ReceiveUndoFollow(context.Context, EventReceiveUndoFollow) error
	}

	EventReceiveFollow struct {
		ActorID          string
		ObjectID         string
		OriginalActivity apports.Dict
	}
	EventReceiveAccept struct {
		ActorID          string
		ObjectID         string
		OriginalActivity apports.Dict
	}
	EventReceiveReject struct {
		ActorID          string
		ObjectID         string
		OriginalActivity apports.Dict
	}
	EventReceiveUndoFollow struct {
		ActorID, ObjectID string
	}
)
