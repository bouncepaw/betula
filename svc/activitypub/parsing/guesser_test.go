// SPDX-FileCopyrightText: 2023 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2026 Danila Gorelko
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package parsing

import (
	"embed"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/nalgeon/be"

	apports "git.sr.ht/~bouncepaw/betula/ports/activitypub"
	settingsports "git.sr.ht/~bouncepaw/betula/ports/settings"
)

//go:embed testdata/*
var fs embed.FS

var testGuesser = NewGuesser(NewNoteParser(func() settingsports.Snapshot {
	return settingsports.Snapshot{SiteURL: "TEST"}
}))

const json1 = `
{
    "@context": "https://www.w3.org/ns/activitystreams",
    "type": "Announce",
    "actor": {
        "type": "Person",
        "id": "https://links.alice",
        "inbox": "https://links.alice/inbox",
        "name": "Alice",
        "preferredUsername": "alice"
    },
    "id": "https://links.alice/84",
    "object": "https://links.bob/42"
}`

const jsonNoId = `
{
    "@context": "https://www.w3.org/ns/activitystreams",
    "type": "Announce",
    "actor": {
        "type": "Person",
        "id": "https://links.alice",
        "inbox": "https://links.alice/inbox",
        "name": "Alice",
        "preferredUsername": "alice"
    },
    "object": "https://links.bob/42"
}`

const jsonBadId = `
{
    "@context": "https://www.w3.org/ns/activitystreams",
    "type": "Announce",
    "actor": {
        "type": "Person",
        "id": "https://links.alice",
        "inbox": "https://links.alice/inbox",
        "name": "Alice",
        "preferredUsername": "alice"
    },
	"id": {"c'était trop beau": 4},
    "object": "https://links.bob/42"
}`

const jsonNoUsername = `
{
    "@context": "https://www.w3.org/ns/activitystreams",
    "type": "Announce",
    "actor": {
        "type": "Person",
        "id": "https://links.alice",
        "inbox": "https://links.alice/inbox",
        "name": "Alice"
    },
    "id": "https://links.alice/84",
    "object": "https://links.bob/42"
}`

const jsonSallyOffered = `
{
  "@context": "https://www.w3.org/ns/activitystreams",
  "summary": "Sally offered the Foo object",
  "type": "Offer",
  "actor": {
    "type": "Person",
    "id": "http://sally.example.org",
    "summary": "Sally"
  },
  "object": "http://example.org/foo"
}`

var table = []struct {
	json   string
	err    error
	report any
}{
	{json1, nil, apports.AnnounceReport{
		ActorID:    "https://links.alice",
		AnnounceID: "https://links.alice/84",
		ObjectID:   "https://links.bob/42",
	}},
	{jsonNoId, ErrNoId, nil},
	{jsonBadId, ErrNoId, nil},
	{jsonSallyOffered, ErrUnknownType, nil},
	// one might want to write many more tests
}

func guessJSON(t *testing.T, raw []byte) (any, error) {
	t.Helper()
	var activity apports.Dict
	if err := json.Unmarshal(raw, &activity); err != nil {
		t.Fatalf("failed to decode activity: %v", err)
	}
	return testGuesser.Guess(activity, raw)
}

func TestGuess(t *testing.T) {
	for _, test := range table {
		report, err := guessJSON(t, []byte(test.json))
		be.True(t, !(test.err != nil && err.Error() != test.err.Error()))
		if report == nil && test.report == nil {
			continue
		}
		be.Equal(t, reflect.TypeOf(report), reflect.TypeOf(test.report))
		switch r := test.report.(type) {
		case apports.AnnounceReport:
			be.Equal(t, r, report.(apports.AnnounceReport))
		default:
			panic("how did this happen")
		}
	}
}
