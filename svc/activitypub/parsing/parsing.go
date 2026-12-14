// SPDX-FileCopyrightText: 2023 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2024 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

// Package parsing parses incoming ActivityPub objects and activities into
// Betula's domain types. It is the inbound counterpart to package assembly.
package parsing

import (
	"fmt"
	"time"

	"git.sr.ht/~bouncepaw/betula/pkg/bxstr"
	apports "git.sr.ht/~bouncepaw/betula/ports/activitypub"
	"git.sr.ht/~bouncepaw/betula/types"
)

var (
	ErrNoType        = fmt.Errorf("type absent or invalid")
	ErrUnknownType   = fmt.Errorf("unknown activity type")
	ErrNotNote       = fmt.Errorf("not a Note")
	ErrEmptyField    = fmt.Errorf("empty field")
	ErrHostMismatch  = fmt.Errorf("host mismatch")
	ErrNoObject      = fmt.Errorf("object absent or invalid")
	ErrNoActor       = fmt.Errorf("actor absent or invalid")
	ErrNoId          = fmt.Errorf("id absent or invalid")
	ErrNotBookmark   = fmt.Errorf("not a bookmark")
	ErrActorMismatch = fmt.Errorf("actor mismatch")
)

func getIDSomehow(activity apports.Dict, field string) string {
	m, ok := activity[field]
	if !ok {
		return ""
	}
	switch v := m.(type) {
	case string:
		if bxstr.IsValidURL(v) {
			return v
		}
		return ""
	}
	dict, ok := m.(apports.Dict)
	if !ok {
		return ""
	}
	id, _ := dict["id"].(string)
	return id
}

func getTime(object apports.Dict, field string) string {
	rfc3339 := getString(object, field)
	t, err := time.Parse(time.RFC3339, rfc3339)
	if err != nil {
		return ""
	}
	return t.Format(types.TimeLayout)
}

func getString(activity apports.Dict, field string) string {
	m := activity[field]
	switch v := m.(type) {
	case string:
		return v
	}
	return ""
}
