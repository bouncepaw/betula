// SPDX-FileCopyrightText: 2023 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2024 Danila Gorelko
// SPDX-FileCopyrightText: 2026 Danila Gorelko
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"
)

const (
	sessionCookieName     = "betula-token"
	sessionCookieLifetime = 365 * 24 * time.Hour
)

var errNoSessionCookie = fmt.Errorf("no session cookie")

type request struct {
	*http.Request
}

func (rq request) SessionToken() (string, error) {
	cookie, err := rq.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		return "", errNoSessionCookie
	}
	return cookie.Value, nil
}

func (rq request) Authorized() bool {
	token, err := rq.SessionToken()
	if err != nil {
		return false
	}
	valid, err := ctrl.SvcAuth.SessionValid(rq.Context(), token)
	if err != nil {
		slog.Error("Failed to validate session", "err", err)
		return false
	}
	return valid
}

// LogIn logs such user in and writes a cookie for them.
func (rq request) LogIn(w http.ResponseWriter) error {
	token, err := ctrl.SvcAuth.StartSession(rq.Context(), rq.UserAgent())
	if err != nil {
		return err
	}
	http.SetCookie(w, newSessionCookie(token, time.Now().Add(sessionCookieLifetime)))
	return nil
}

// LogOut logs the user in the request out and rewrites the cookie in to an empty one.
func (rq request) LogOut(w http.ResponseWriter) error {
	token, err := rq.SessionToken()
	if errors.Is(err, errNoSessionCookie) {
		return nil
	}
	http.SetCookie(w, newSessionCookie("", time.Unix(0, 0)))
	return ctrl.SvcAuth.StopSession(rq.Context(), token)
}

func newSessionCookie(val string, expires time.Time) *http.Cookie {
	return &http.Cookie{
		Name:     sessionCookieName,
		Value:    val,
		Expires:  expires,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
}
