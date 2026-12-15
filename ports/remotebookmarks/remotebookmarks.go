// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package remotebookmarksports

import (
	"context"
	"fmt"

	"git.sr.ht/~bouncepaw/betula/types"
)

var (
	ErrFailedToFetchAuthor = fmt.Errorf("failed to fetch author")
	ErrActorMismatch       = fmt.Errorf("actor mismatch")
	ErrFailedToDelete      = fmt.Errorf("failed to delete")
	ErrUnknownBookmark     = fmt.Errorf("unknown bookmark")
)

type (
	RemoteBookmarkRepository interface {
		Exists(id string) (bool, error)
		GetActorIDFor(bookmarkID string) (string, error)
		Delete(ctx context.Context, bookmarkID, actorID string) error

		GetRemoteBookmarksBy(authorID string, page uint) (bookmarks []types.RemoteBookmark, total uint)
		GetRemoteBookmarks(page uint) (bookmarks []types.RemoteBookmark, total uint)
		GetRemoteBookmarkByID(bookmarkID string) (types.RemoteBookmark, bool)
		InsertRemoteBookmark(b types.RemoteBookmark)
		UpdateRemoteBookmark(b types.RemoteBookmark)
	} // TODO: Add error and context to the signatures.

	Service interface {
		Render(context.Context, []types.RemoteBookmark) ([]types.RenderedRemoteBookmark, error)
		GetRemoteBookmarkByID(ctx context.Context, id string) (types.RemoteBookmark, error)

		ReceiveCreateBookmark(context.Context, EventCreateBookmark) error
		ReceiveUpdateBookmark(context.Context, EventUpdateBookmark) error
		ReceiveDeleteBookmark(context.Context, EventDeleteBookmark) error
	}

	EventCreateBookmark struct {
		Bookmark types.RemoteBookmark
	}
	EventUpdateBookmark struct {
		Bookmark types.RemoteBookmark
		ActorID  string
	}
	EventDeleteBookmark struct {
		ActorID    string
		BookmarkID string
	}
)
