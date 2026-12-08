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
	"git.sr.ht/~bouncepaw/betula/fediverse/signing"
	apgw "git.sr.ht/~bouncepaw/betula/gateways/activitypub"
	webfingergw "git.sr.ht/~bouncepaw/betula/gateways/webfinger"
	wwwgw "git.sr.ht/~bouncepaw/betula/gateways/www"
	"git.sr.ht/~bouncepaw/betula/jobs"
	"git.sr.ht/~bouncepaw/betula/settings"
	apsvc "git.sr.ht/~bouncepaw/betula/svc/activitypub"
	"git.sr.ht/~bouncepaw/betula/svc/activitypub/assembly"
	"git.sr.ht/~bouncepaw/betula/svc/activitypub/parsing"
	archivingsvc "git.sr.ht/~bouncepaw/betula/svc/archiving"
	authsvc "git.sr.ht/~bouncepaw/betula/svc/auth"
	feedssvc "git.sr.ht/~bouncepaw/betula/svc/feeds"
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

	svcAuth := authsvc.New(db.NewCredentialsRepo(), db.NewSessionsRepo(), settings.Index)

	if resetPassword {
		if err := svcAuth.ResetPassword(context.Background()); err != nil {
			slog.Error("Failed to reset password", "err", err)
			os.Exit(1)
		}
		fmt.Println("Password reset successfully.")
	}

	fmt.Println("Hello Betula!")

	settings.Index()
	// If the user provided a non-zero port, use it. Write it to the DB. It will be picked up later by settings.Index(). If they did not provide such a port, whatever, settings.Index() will figure something out 🙏
	if port > 0 {
		settings.WritePort(port)
	}
	signing.EnsureKeysFromDatabase()
	go jobs.ListenAndWhisper()
	web.StartServer(newController(svcAuth))
}

func newController(svcAuth *authsvc.Service) web.Controller {
	var (
		repoLike           = db.NewLikeRepo()
		repoLikeCollection = db.NewLikeCollectionRepo()
		repoNotif          = db.New()
		repoActor          = db.NewActorRepo()
		repoLocalBookmark  = db.NewLocalBookmarksRepo()
		repoRemoteBookmark = db.NewRemoteBookmarkRepo()
		repoArchives       = db.NewArchivesRepo()
		repoRemarks        = db.NewRemarksRepo()
		repoSettings       = &db.SettingsRepo{}
		repoTags           = db.NewTagsRepo()
		repoSearch         = db.NewSearchRepo()

		obeliskFetcher = archivingsvc.NewObeliskFetcher()
		activityPub    = apgw.NewActivityPub(repoActor, repoRemoteBookmark)
		www            = wwwgw.New(settings.UserAgent)
		htmlSanitizer  = wwwgw.NewSanitizer()
		webfinger      = webfingergw.New()
		asm            = assembly.New(settings.SiteURL, settings.AdminUsername)
		guesser        = parsing.NewGuesser(settings.SiteURL)

		// One day, all shall be in services!
		svcSettings  = settingssvc.New(repoSettings, "v1.9.1", settings.SiteDomain)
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
			settings.FederationEnabled,
		)
		svcRemoteBookmarks = remotebookmarkssvc.New(
			htmlSanitizer,
			repoLocalBookmark,
			repoRemoteBookmark,
			activityPub,
			settings.SiteURL,
			settings.AdminUsername,
			settings.SiteDomain,
		)
		svcFeeds     = feedssvc.New(repoLocalBookmark)
		svcSearching = searchsvc.New(repoSearch)
		svcHelping   = helpingsvc.New()
		svcImEx      = imexsvc.New(repoLocalBookmark, www, settings.SiteName)
		svcFollow    = apsvc.NewFollowService(repoActor, www, activityPub, webfinger, asm)
	)

	if err := svcSettings.ApplyLoggingSettings(context.Background()); err != nil {
		slog.Error("Failed to apply logging settings", "err", err)
	}

	return web.Controller{
		SvcAuth:      svcAuth,
		SvcNotif:     svcNotif,
		SvcArchiving: svcArchiving,
		SvcLiking:    svcLiking,
		SvcRemarking: svcRemarking,
		SvcFeeds:     svcFeeds,
		SvcSearching: svcSearching,
		SvcHelping:   svcHelping,
		SvcSettings:  svcSettings,
		SvcImEx:      svcImEx,
		SvcFollow:    svcFollow,

		SvcRemoteBookmarks: svcRemoteBookmarks,

		ActivityPub:   activityPub,
		WWW:           www,
		HTMLSanitizer: htmlSanitizer,
		Assembly:      asm,
		Guesser:       guesser,

		RepoRemoteBookmark: repoRemoteBookmark,
		RepoActor:          repoActor,
		RepoRemarks:        repoRemarks,
		RepoTags:           repoTags,
		RepoLocalBookmarks: repoLocalBookmark,
	}
}
