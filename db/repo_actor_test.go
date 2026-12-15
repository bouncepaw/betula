// SPDX-FileCopyrightText: 2025 Danila Gorelko
// SPDX-FileCopyrightText: 2026 Danila Gorelko
//
// SPDX-License-Identifier: AGPL-3.0-only

package db

import (
	"database/sql"
	"testing"

	"github.com/nalgeon/be"

	"git.sr.ht/~bouncepaw/betula/types"
)

func TestGetRemoteBookmarks(t *testing.T) {
	InitInMemoryDB()
	ctx := t.Context()
	actorRepo := NewActorRepo()
	actor1 := validActor("https://example.com/actor1", "actor1")
	actor2 := validActor("https://example.com/actor2", "actor2")
	be.Err(t, actorRepo.StoreActor(ctx, actor1), nil)
	be.Err(t, actorRepo.StoreActor(ctx, actor2), nil)
	be.Err(t, actorRepo.AddPendingFollowing(ctx, actor1.ID), nil)
	be.Err(t, actorRepo.MarkAsSurelyFollowing(ctx, actor1.ID), nil)
	bookmark1 := types.RemoteBookmark{
		ID:          "https://example.com/bookmark1",
		ActorID:     actor1.ID,
		Title:       "Bookmark from followed user",
		URL:         "https://example.com/1",
		PublishedAt: "2023-01-01T00:00:00Z",
	}
	bookmark2 := types.RemoteBookmark{
		ID:          "https://example.com/bookmark2",
		ActorID:     actor2.ID,
		Title:       "Bookmark from unfollowed user",
		URL:         "https://example.com/2",
		PublishedAt: "2023-01-02T00:00:00Z",
	}

	var repoRemoteBookmarks = NewRemoteBookmarkRepo()

	repoRemoteBookmarks.InsertRemoteBookmark(bookmark1)
	repoRemoteBookmarks.InsertRemoteBookmark(bookmark2)
	bookmarks, total := repoRemoteBookmarks.GetRemoteBookmarks(1)
	be.Equal(t, total, 1)
	be.Equal(t, len(bookmarks), 1)
	be.Equal(t, bookmarks[0].ID, bookmark1.ID)
	be.Err(t, actorRepo.AddPendingFollowing(ctx, actor2.ID), nil)
	be.Err(t, actorRepo.MarkAsSurelyFollowing(ctx, actor2.ID), nil)
	bookmarks, total = repoRemoteBookmarks.GetRemoteBookmarks(1)
	be.Equal(t, total, 2)
}

func validActor(id, username string) types.Actor {
	a := types.Actor{
		ID:                id,
		Inbox:             id + "/inbox",
		PreferredUsername: username,
		DisplayedName:     username,
		Domain:            "example.com",
	}
	a.PublicKey.ID = id + "#main-key"
	a.PublicKey.Owner = id
	a.PublicKey.PublicKeyPEM = "PEM"
	return a
}

func TestGetRemoteBookmarks_Empty(t *testing.T) {
	InitInMemoryDB()

	var repoRemoteBookmarks = NewRemoteBookmarkRepo()
	bookmarks, total := repoRemoteBookmarks.GetRemoteBookmarks(1)
	be.Equal(t, total, 0)
	be.Equal(t, len(bookmarks), 0)
}

func TestSubscriptionStatus(t *testing.T) {
	const id = "https://example.com/actor"
	tests := []struct {
		name  string
		setup func(t *testing.T, repo *ActorRepo)
		want  types.SubscriptionRelation
	}{
		{
			name:  "none",
			setup: func(t *testing.T, repo *ActorRepo) {},
			want:  types.SubscriptionNone,
		},
		{
			name: "pending",
			setup: func(t *testing.T, repo *ActorRepo) {
				be.Err(t, repo.AddPendingFollowing(t.Context(), id), nil)
			},
			want: types.SubscriptionPending,
		},
		{
			name: "i follow",
			setup: func(t *testing.T, repo *ActorRepo) {
				be.Err(t, repo.AddPendingFollowing(t.Context(), id), nil)
				be.Err(t, repo.MarkAsSurelyFollowing(t.Context(), id), nil)
			},
			want: types.SubscriptionIFollow,
		},
		{
			name: "they follow",
			setup: func(t *testing.T, repo *ActorRepo) {
				be.Err(t, repo.AddFollower(t.Context(), id), nil)
			},
			want: types.SubscriptionTheyFollow,
		},
		{
			name: "mutual",
			setup: func(t *testing.T, repo *ActorRepo) {
				be.Err(t, repo.AddPendingFollowing(t.Context(), id), nil)
				be.Err(t, repo.MarkAsSurelyFollowing(t.Context(), id), nil)
				be.Err(t, repo.AddFollower(t.Context(), id), nil)
			},
			want: types.SubscriptionMutual,
		},
		{
			name: "pending mutual",
			setup: func(t *testing.T, repo *ActorRepo) {
				be.Err(t, repo.AddPendingFollowing(t.Context(), id), nil)
				be.Err(t, repo.AddFollower(t.Context(), id), nil)
			},
			want: types.SubscriptionPendingMutual,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			InitInMemoryDB()
			repo := NewActorRepo()
			tt.setup(t, repo)
			got, err := repo.SubscriptionStatus(t.Context(), id)
			be.Err(t, err, nil)
			be.Equal(t, got, tt.want)
		})
	}
}
func TestFollowListsCarrySubscriptionStatus(t *testing.T) {
	InitInMemoryDB()
	ctx := t.Context()
	repo := NewActorRepo()

	pending := validActor("https://example.com/pending", "pending")
	mutual := validActor("https://example.com/mutual", "mutual")
	follower := validActor("https://example.com/follower", "follower")
	pendingMutual := validActor("https://example.com/pendingmutual", "pendingmutual")
	for _, a := range []types.Actor{pending, mutual, follower, pendingMutual} {
		be.Err(t, repo.StoreActor(ctx, a), nil)
	}

	be.Err(t, repo.AddPendingFollowing(ctx, pending.ID), nil)
	be.Err(t, repo.AddPendingFollowing(ctx, mutual.ID), nil)
	be.Err(t, repo.MarkAsSurelyFollowing(ctx, mutual.ID), nil)
	be.Err(t, repo.AddFollower(ctx, mutual.ID), nil)
	be.Err(t, repo.AddFollower(ctx, follower.ID), nil)
	be.Err(t, repo.AddPendingFollowing(ctx, pendingMutual.ID), nil)
	be.Err(t, repo.AddFollower(ctx, pendingMutual.ID), nil)

	statuses := func(actors []types.Actor) map[string]types.SubscriptionRelation {
		m := make(map[string]types.SubscriptionRelation, len(actors))
		for _, a := range actors {
			be.Equal(t, a.PublicKey.PublicKeyPEM, "PEM")
			m[a.ID] = a.SubscriptionStatus
		}
		return m
	}

	following, err := repo.GetFollowing(ctx)
	be.Err(t, err, nil)
	be.Equal(t, statuses(following), map[string]types.SubscriptionRelation{
		pending.ID:       types.SubscriptionPending,
		mutual.ID:        types.SubscriptionMutual,
		pendingMutual.ID: types.SubscriptionPendingMutual,
	})

	followers, err := repo.GetFollowers(ctx)
	be.Err(t, err, nil)
	be.Equal(t, statuses(followers), map[string]types.SubscriptionRelation{
		mutual.ID:        types.SubscriptionMutual,
		follower.ID:      types.SubscriptionTheyFollow,
		pendingMutual.ID: types.SubscriptionPendingMutual,
	})

	for _, a := range following {
		want, err := repo.SubscriptionStatus(ctx, a.ID)
		be.Err(t, err, nil)
		be.Equal(t, a.SubscriptionStatus, want)
	}
}

func TestGetActorByID(t *testing.T) {
	InitInMemoryDB()
	ctx := t.Context()
	repo := NewActorRepo()

	a := validActor("https://example.com/actor", "actor")
	be.Err(t, repo.StoreActor(ctx, a), nil)
	got, err := repo.GetActorByID(ctx, a.ID)
	be.Err(t, err, nil)
	be.Equal(t, got.PreferredUsername, "actor")
	be.Equal(t, got.PublicKey.PublicKeyPEM, "PEM")

	odd := validActor("https://example.com/odd", "odd")
	odd.PublicKey.Owner = "https://example.com/someone-else"
	be.True(t, repo.StoreActor(ctx, odd) != nil)
	_, err = repo.GetActorByID(ctx, odd.ID)
	be.Err(t, err, sql.ErrNoRows)

	_, err = repo.GetActorByID(ctx, "https://example.com/nobody")
	be.Err(t, err, sql.ErrNoRows)
}
