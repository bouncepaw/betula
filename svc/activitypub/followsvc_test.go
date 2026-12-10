// SPDX-FileCopyrightText: 2025 Danila Gorelko
// SPDX-FileCopyrightText: 2026 Danila Gorelko
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package apsvc

import (
	"testing"

	"github.com/nalgeon/be"

	"git.sr.ht/~bouncepaw/betula/db"
	apgw "git.sr.ht/~bouncepaw/betula/gateways/activitypub"
	webfingerports "git.sr.ht/~bouncepaw/betula/ports/webfinger"
	"git.sr.ht/~bouncepaw/betula/svc/activitypub/assembly"
	"git.sr.ht/~bouncepaw/betula/svc/activitypub/parsing"
	"git.sr.ht/~bouncepaw/betula/svc/activitypub/signing"
	signingshim "git.sr.ht/~bouncepaw/betula/svc/activitypub/signing/legacyshim"
	settingssvc "git.sr.ht/~bouncepaw/betula/svc/settings"
	settingshim "git.sr.ht/~bouncepaw/betula/svc/settings/legacyshim"
	"git.sr.ht/~bouncepaw/betula/types"
)

type fakeWebFinger struct {
	ids map[string]string
}

func (f fakeWebFinger) DereferenceAcct(acct webfingerports.Acct) (string, error) {
	return f.ids[acct.String()], nil
}

func TestUnfollowRemovesFollowingOnSendError(t *testing.T) {
	db.InitInMemoryDB()
	svcSettings := settingssvc.New(db.NewSettingsRepo(), db.NewLocalBookmarksRepo(), "test")
	be.Err(t, svcSettings.Reload(t.Context()), nil)
	settingshim.Use(svcSettings.Current)
	signer, err := signing.New(t.Context(), db.NewSettingsRepo(), db.NewActorRepo(), svcSettings.Current)
	be.Err(t, err, nil)
	signingshim.Use(signer)
	asm := assembly.New(settingshim.Current)

	actor := types.Actor{
		ID:                "https://betula.klava.wiki/@dan",
		Inbox:             "http://127.0.0.1:0/inbox", // invalid port to force client error
		PreferredUsername: "dan",
		DisplayedName:     "dan",
		Summary:           "",
		Domain:            "betula.klava.wiki",
	}
	actor.PublicKey.ID = actor.ID + "#main-key"
	actor.PublicKey.Owner = actor.ID
	actor.PublicKey.PublicKeyPEM = signer.PublicKey()

	ctx := t.Context()
	repo := db.NewActorRepo()
	be.Err(t, repo.StoreActor(ctx, actor), nil)
	be.Err(t, repo.AddPendingFollowing(ctx, actor.ID), nil)

	webfinger := fakeWebFinger{ids: map[string]string{
		"acct:dan@betula.klava.wiki": actor.ID,
	}}
	activityPub := apgw.NewActivityPub(repo, db.NewRemoteBookmarkRepo(), parsing.NewNoteParser(svcSettings.Current), svcSettings.Current, signer)
	svc := NewFollowService(repo, nil, activityPub, webfinger, asm, db.New(), svcSettings.Current)
	be.Err(t, svc.Unfollow(ctx, "@dan@betula.klava.wiki"), nil)

	status, err := repo.SubscriptionStatus(ctx, actor.ID)
	be.Err(t, err, nil)
	be.Equal(t, status, types.SubscriptionNone)
}
