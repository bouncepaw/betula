// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package settingshim

import settingsports "git.sr.ht/~bouncepaw/betula/ports/settings"

var current func() settingsports.Snapshot

// Deprecated: use settingsports.Snapshot.
func Use(fn func() settingsports.Snapshot) { current = fn }

// Deprecated: use settingsports.Snapshot.
func Current() settingsports.Snapshot { return current() }

// Deprecated: use settingsports.Snapshot.
func AdminUsername() string { return current().AdminUsername }

// Deprecated: use settingsports.Snapshot.
func SiteURL() string { return current().SiteURL }

// Deprecated: use settingsports.Snapshot.
func UserAgent() string { return current().UserAgent }
