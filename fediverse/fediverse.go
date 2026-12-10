// SPDX-FileCopyrightText: 2024 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2025 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2026 Danila Gorelko
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

// Package fediverse has some of the Fediverse-related functions.
package fediverse

import (
	"net/http"
	"time"

	"git.sr.ht/~bouncepaw/betula/db"
	"git.sr.ht/~bouncepaw/betula/svc/activitypub/parsing"
	settingshim "git.sr.ht/~bouncepaw/betula/svc/settings/legacyshim"
)

var client = http.Client{
	Timeout: 2 * time.Second,
}

var (
	actorRepo  = db.NewActorRepo()
	noteParser = parsing.NewNoteParser(settingshim.Current)
)

func OurID() string {
	return settingshim.SiteURL() + "/@" + settingshim.AdminUsername()
}
