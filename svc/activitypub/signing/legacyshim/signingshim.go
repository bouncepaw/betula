// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

// Package signingshim provides intermediary access to request signing for packages that do not get the signer injected. Make sure access to it is initialized with Use.
package signingshim

import (
	"net/http"

	apports "git.sr.ht/~bouncepaw/betula/ports/activitypub"
)

var signer apports.Signer

// Deprecated: use apports.Signer injected.
func Use(s apports.Signer) { signer = s }

// Deprecated: use apports.Signer.SignRequest injected.
func SignRequest(rq *http.Request, content []byte) { signer.SignRequest(rq, content) }
