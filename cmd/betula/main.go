// SPDX-FileCopyrightText: 2022-2026 Betula contributors
//
// SPDX-License-Identifier: AGPL-3.0-only

// Command betula runs Betula, a personal link collection software.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"git.sr.ht/~bouncepaw/betula/db"
	apgw "git.sr.ht/~bouncepaw/betula/gateways/activitypub"
	fedisearchgw "git.sr.ht/~bouncepaw/betula/gateways/fedisearch"
	webfingergw "git.sr.ht/~bouncepaw/betula/gateways/webfinger"
	wwwgw "git.sr.ht/~bouncepaw/betula/gateways/www"
	apsvc "git.sr.ht/~bouncepaw/betula/svc/activitypub"
	"git.sr.ht/~bouncepaw/betula/svc/activitypub/assembly"
	"git.sr.ht/~bouncepaw/betula/svc/activitypub/parsing"
	"git.sr.ht/~bouncepaw/betula/svc/activitypub/signing"
	archivingsvc "git.sr.ht/~bouncepaw/betula/svc/archiving"
	authsvc "git.sr.ht/~bouncepaw/betula/svc/auth"
	bookmarkssvc "git.sr.ht/~bouncepaw/betula/svc/bookmarks"
	fedisearchsvc "git.sr.ht/~bouncepaw/betula/svc/fedisearch"
	feedssvc "git.sr.ht/~bouncepaw/betula/svc/feeds"
	followingsvc "git.sr.ht/~bouncepaw/betula/svc/following"
	helpingsvc "git.sr.ht/~bouncepaw/betula/svc/helping"
	imexsvc "git.sr.ht/~bouncepaw/betula/svc/imex"
	likingsvc "git.sr.ht/~bouncepaw/betula/svc/liking"
	notifsvc "git.sr.ht/~bouncepaw/betula/svc/notif"
	remarkingsvc "git.sr.ht/~bouncepaw/betula/svc/remarking"
	remotebookmarkssvc "git.sr.ht/~bouncepaw/betula/svc/remotebookmarks"
	searchsvc "git.sr.ht/~bouncepaw/betula/svc/searching"
	settingssvc "git.sr.ht/~bouncepaw/betula/svc/settings"
	"git.sr.ht/~bouncepaw/betula/web"
	_ "git.sr.ht/~bouncepaw/betula/web" // For init()
)

func main() {
	slog.SetLogLoggerLevel(slog.LevelDebug)
	var (
		port          uint
		versionFlag   bool
		resetPassword bool
	)

	flag.BoolVar(&versionFlag, "version", false, "Print version and exit.")
	flag.UintVar(&port, "port", 0, "Port number. "+
		"The value gets written to a database file and is used immediately.")
	flag.BoolVar(&resetPassword, "reset-password", false, "Reset password in the database.")
	flag.Usage = func() {
		_, _ = fmt.Fprintf(
			flag.CommandLine.Output(),
			"Usage: %s DB_PATH.betula\n",
			os.Args[0],
		)
		flag.PrintDefaults()
	}
	flag.Parse()

	if versionFlag {
		fmt.Printf("Betula %s\n", "v1.9.1")
		return
	}

	if len(flag.Args()) < 1 {
		slog.Error("Pass a database file name!")
		os.Exit(1)
	}

	filename, err := filepath.Abs(flag.Arg(0))
	if err != nil {
		slog.Error("Failed to resolve database path", "err", err)
		os.Exit(1)
	}

	db.Initialize(filename)
	defer db.Finalize()

	svcSettings := settingssvc.New(db.NewSettingsRepo(), db.NewLocalBookmarksRepo(), "v1.9.1")
	svcAuth := authsvc.New(db.NewCredentialsRepo(), db.NewSessionsRepo(), svcSettings.Reload)

	if resetPassword {
		if err := svcAuth.ResetPassword(context.Background()); err != nil {
			slog.Error("Failed to reset password", "err", err)
			os.Exit(1)
		}
		fmt.Println("Password reset successfully.")
	}

	fmt.Println("Hello Betula!")

	if err := svcSettings.Reload(context.Background()); err != nil {
		slog.Error("Failed to read settings", "err", err)
		os.Exit(1)
	}
	// If the user provided a non-zero port, use it. Write it to the DB. It will be picked up later by svcSettings.Reload(). If they did not provide such a port, whatever, svcSettings.Reload() will figure something out 🙏
	if port > 0 {
		if err := svcSettings.SetPort(context.Background(), port); err != nil {
			slog.Error("Failed to write port", "err", err)
			os.Exit(1)
		}
	}
	signer, err := signing.New(context.Background(), db.NewSettingsRepo(), db.NewActorRepo(), svcSettings.Current)
	if err != nil {
		slog.Error("Failed to set up keys", "err", err)
		os.Exit(1)
	}
	web.StartServer(newController(svcSettings, svcAuth, signer))
}

func newController(
	svcSettings *settingssvc.Service,
	svcAuth *authsvc.Service,
	signer *signing.Signer,
) web.Controller {
	var (
		repoLike           = db.NewLikeRepo()
		repoLikeCollection = db.NewLikeCollectionRepo()
		repoNotif          = db.New()
		repoActor          = db.NewActorRepo()
		repoLocalBookmark  = db.NewLocalBookmarksRepo()
		repoRemoteBookmark = db.NewRemoteBookmarkRepo()
		repoArchives       = db.NewArchivesRepo()
		repoRemarks        = db.NewRemarksRepo()
		repoTags           = db.NewTagsRepo()
		repoSearch         = db.NewSearchRepo()

		obeliskFetcher = archivingsvc.NewObeliskFetcher()
		noteParser     = parsing.NewNoteParser(svcSettings.Current)
		activityPub    = apgw.NewActivityPub(repoActor, repoRemoteBookmark, noteParser, svcSettings.Current, signer)
		www            = wwwgw.New(svcSettings.Current)
		htmlSanitizer  = wwwgw.NewSanitizer()
		webfinger      = webfingergw.New(svcSettings.Current)
		asm            = assembly.New(svcSettings.Current)
		guesser        = parsing.NewGuesser(noteParser)
		actorResolver  = apsvc.NewActorResolver(repoActor, www, activityPub, webfinger)

		// One day, all shall be in services!
		svcNotif     = notifsvc.New(repoNotif)
		svcArchiving = archivingsvc.New(obeliskFetcher, repoArchives)
		svcLiking    = likingsvc.New(
			repoLike,
			repoLikeCollection,
			repoLocalBookmark,
			repoNotif,
			activityPub,
			asm)
		svcRemarking = remarkingsvc.New(
			activityPub,
			repoRemarks,
			repoRemoteBookmark,
			repoActor,
			asm,
			repoNotif,
			svcSettings.Current,
		)
		svcRemoteBookmarks = remotebookmarkssvc.New(
			htmlSanitizer,
			repoLocalBookmark,
			repoRemoteBookmark,
			repoActor,
			activityPub,
			svcSettings.Current,
		)
		svcFeeds     = feedssvc.New(repoLocalBookmark, svcSettings.Current)
		svcSearching = searchsvc.New(repoSearch)
		svcHelping   = helpingsvc.New()
		svcImEx      = imexsvc.New(repoLocalBookmark, www, svcSettings.Current)
		svcFollowing = followingsvc.New(
			repoActor,
			activityPub,
			actorResolver,
			asm,
			repoNotif,
			svcSettings.Current,
		)
		svcBookmarks  = bookmarkssvc.New(repoLocalBookmark, asm, activityPub, svcSettings.Current)
		svcFediSearch = fedisearchsvc.New(
			repoActor,
			fedisearchgw.New(signer, svcSettings.Current),
			noteParser,
			svcRemoteBookmarks,
			svcSettings.Current,
		)
	)

	if err := svcSettings.ApplyLoggingSettings(context.Background()); err != nil {
		slog.Error("Failed to apply logging settings", "err", err)
	}

	return web.Controller{
		SvcAuth:            svcAuth,
		SvcNotif:           svcNotif,
		SvcArchiving:       svcArchiving,
		SvcLiking:          svcLiking,
		SvcRemarking:       svcRemarking,
		SvcFeeds:           svcFeeds,
		SvcSearching:       svcSearching,
		SvcHelping:         svcHelping,
		SvcSettings:        svcSettings,
		SvcBookmarks:       svcBookmarks,
		SvcImEx:            svcImEx,
		SvcFollowing:       svcFollowing,
		SvcFediSearch:      svcFediSearch,
		SvcRemoteBookmarks: svcRemoteBookmarks,

		ActivityPub:   activityPub,
		WWW:           www,
		HTMLSanitizer: htmlSanitizer,
		Assembly:      asm,
		ActorResolver: actorResolver,
		Guesser:       guesser,
		Signer:        signer,

		RepoRemoteBookmark: repoRemoteBookmark,
		RepoActor:          repoActor,
		RepoRemarks:        repoRemarks,
		RepoTags:           repoTags,
		RepoLocalBookmarks: repoLocalBookmark,
	}
}
