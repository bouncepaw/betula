// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package bookmarksports

import (
	"context"
	"fmt"

	"git.sr.ht/~bouncepaw/betula/types"
)

var ErrNotFound = fmt.Errorf("bookmark not found")

type (
	Repository interface {
		GetBookmarkByID(context.Context, int) (types.Bookmark, error)
		InsertBookmark(context.Context, types.Bookmark) (int64, error)
		EditBookmark(context.Context, types.Bookmark) error
		DeleteBookmark(ctx context.Context, id int) error
	}

	Service interface {
		// Save saves a new bookmark and returns its id. Public bookmarks are federated in the background.
		Save(ctx context.Context, bookmark types.Bookmark) (int64, error)
		// Edit saves changes to an existing bookmark. Changes to public bookmarks, including changes of visibility, are federated in the background.
		Edit(ctx context.Context, bookmark types.Bookmark) error
		// Delete deletes the bookmark. Deletion of a public bookmark is federated in the background. Returns ErrNotFound if there is no such bookmark.
		Delete(ctx context.Context, id int) error
	}
)
