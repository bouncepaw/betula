// SPDX-FileCopyrightText: 2025 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2026 Danila Gorelko
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package fedisearchsvc

import (
	"math/rand"
	"slices"
	"strings"
	"testing"

	fedisearchports "git.sr.ht/~bouncepaw/betula/ports/fedisearch"

	"github.com/nalgeon/be"
)

func TestRequestsToMake(t *testing.T) {
	type fields struct {
		query    string
		seen     map[string]int
		expected map[string]int
		unseen   []string
		ourID    string
	}
	tests := []struct {
		name   string
		fields fields
		want   []fedisearchports.Request
	}{
		{
			"A/First page",
			fields{
				query:    "A",
				seen:     nil,
				expected: nil,
				unseen:   []string{"Alice", "Bob", "Charlie", "David"},
				ourID:    "Betulizer",
			},
			[]fedisearchports.Request{
				{Version: "v1", Query: "A", Limit: 15, Offset: 0, From: "Betulizer", To: "Alice"},
				{Version: "v1", Query: "A", Limit: 15, Offset: 0, From: "Betulizer", To: "Bob"},
				{Version: "v1", Query: "A", Limit: 15, Offset: 0, From: "Betulizer", To: "Charlie"},
				{Version: "v1", Query: "A", Limit: 20, Offset: 0, From: "Betulizer", To: "David"},
			},
		},
		{
			"A/Second page",
			fields{
				query: "A",
				seen: map[string]int{
					"Alice": 15, "Bob": 15, "Charlie": 15, "David": 20,
				},
				expected: map[string]int{
					"Alice": 77, "Bob": 4, "David": 17, // Charlie depleted
				},
				unseen: nil,
				ourID:  "Betulizer",
			},
			[]fedisearchports.Request{ // Returns 66 bookmarks here
				{Version: "v1", Query: "A", Limit: 45, Offset: 15, From: "Betulizer", To: "Alice"},
				{Version: "v1", Query: "A", Limit: 4, Offset: 15, From: "Betulizer", To: "Bob"},
				{Version: "v1", Query: "A", Limit: 17, Offset: 20, From: "Betulizer", To: "David"},
			},
		},
		{
			"A/Third page",
			fields{
				query: "A",
				seen: map[string]int{
					"Alice": 15 + 45, "Bob": 15 + 4, "Charlie": 15, "David": 20 + 17,
				},
				expected: map[string]int{
					"Alice": 17, // Only Alice stands.
				},
				unseen: nil,
				ourID:  "Betulizer",
			},
			[]fedisearchports.Request{
				{Version: "v1", Query: "A", Limit: 17, Offset: 15 + 45, From: "Betulizer", To: "Alice"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &fedisearchports.State{
				Query:    tt.fields.query,
				Seen:     tt.fields.seen,
				Expected: tt.fields.expected,
				Unseen:   tt.fields.unseen,
			}
			// NOTE(bouncepaw): this very special seed was used to pick
			// test values very precisely. I pray nothing ever breaks,
			// because changing the test values would be a chore.
			random := rand.New(rand.NewSource(0b0111001101100001011011000110000101101101))
			reqs := slices.SortedFunc(
				slices.Values(requestsToMake(s, tt.fields.ourID, random)),
				func(e fedisearchports.Request, e2 fedisearchports.Request) int {
					return strings.Compare(e.To, e2.To)
				},
			)
			be.Equal(t, reqs, tt.want)
		})
	}
}
