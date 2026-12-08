// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package authports

import (
	"context"
	"database/sql"
	"fmt"

	"git.sr.ht/~bouncepaw/betula/types"
)

var ErrAlreadyRegistered = fmt.Errorf("admin account is already set up")

type (
	CredentialsRepository interface {
		Credentials(ctx context.Context) (name, hash sql.NullString, err error)
		SetCredentials(ctx context.Context, name, hash string) error
		ResetPassword(ctx context.Context) error
	}

	SessionsRepository interface {
		AddSession(ctx context.Context, token, userAgent string) error
		SessionExists(ctx context.Context, token string) (bool, error)
		StopSession(ctx context.Context, token string) error
		StopAllSessions(ctx context.Context, excludeToken string) error
		Sessions(ctx context.Context) ([]types.Session, error)
	}

	Service interface {
		// Ready returns if the admin account is set up. If it is not, Betula should demand it and refuse to work until then.
		Ready(ctx context.Context) (bool, error)
		Register(ctx context.Context, name, pass string) error
		// CredentialsMatch checks if the credentials match.
		CredentialsMatch(ctx context.Context, name, pass string) (bool, error)
		ResetPassword(ctx context.Context) error

		StartSession(ctx context.Context, userAgent string) (token string, err error)
		SessionValid(ctx context.Context, token string) (bool, error)
		// StopSession ends the session with the given token.
		StopSession(ctx context.Context, token string) error
		// StopAllSessions ends every session except the one with excludeToken.
		StopAllSessions(ctx context.Context, excludeToken string) error
		Sessions(ctx context.Context, currentToken string) ([]types.Session, error)
	}
)
