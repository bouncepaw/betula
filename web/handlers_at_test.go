// SPDX-FileCopyrightText: 2026 Danila Gorelko
//
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"git.sr.ht/~bouncepaw/betula/db"
	authsvc "git.sr.ht/~bouncepaw/betula/svc/auth"
	settingssvc "git.sr.ht/~bouncepaw/betula/svc/settings"
	"git.sr.ht/~bouncepaw/betula/types"
	"github.com/nalgeon/be"
)

func TestHandlerAtRedirectsOwnRemoteProfileToIndex(t *testing.T) {
	db.InitInMemoryDB()
	ctrl.SvcSettings = settingssvc.New(db.NewSettingsRepo(), db.NewLocalBookmarksRepo(), "test")
	ctrl.SvcAuth = authsvc.New(db.NewCredentialsRepo(), db.NewSessionsRepo(), ctrl.SvcSettings.Reload)
	be.Err(t, ctrl.SvcAuth.Register(t.Context(), "bob", "password"), nil)
	be.Err(t, ctrl.SvcSettings.SaveSettings(t.Context(), types.Settings{SiteURL: "https://example.com"}), nil)
	r := httptest.NewRequest(http.MethodGet, "/@bob@example.com", nil)
	w := httptest.NewRecorder()
	handlerAt(w, r)
	res := w.Result()
	be.Equal(t, res.StatusCode, http.StatusSeeOther)
	be.Equal(t, res.Header.Get("Location"), "/")
}
