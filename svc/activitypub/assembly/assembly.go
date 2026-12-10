// SPDX-FileCopyrightText: 2023 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2024 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

// Package assembly builds outgoing ActivityPub activities and objects.
// The actor is derived from the current settings on each call.
package assembly

import (
	apports "git.sr.ht/~bouncepaw/betula/ports/activitypub"
	settingsports "git.sr.ht/~bouncepaw/betula/ports/settings"
)

const atContext = "https://www.w3.org/ns/activitystreams"
const publicAudience = "https://www.w3.org/ns/activitystreams#Public"

type Assembler struct {
	settings func() settingsports.Snapshot
}

var _ apports.Assembly = (*Assembler)(nil)

func New(settings func() settingsports.Snapshot) *Assembler {
	return &Assembler{
		settings: settings,
	}
}

// actor is the actor to use for outgoing activities. It is derived from the
// current settings on every call, so settings changes take effect at once.
func (asm *Assembler) actor() string {
	settings := asm.settings()
	username := settings.AdminUsername
	if username == "" {
		username = "betula"
	}
	return settings.SiteURL + "/@" + username
}
