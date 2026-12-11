// SPDX-FileCopyrightText: 2026 Iaroslav Angliuster <https://mysh.dev>
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package settingsports

import (
	"context"
	"database/sql"
	"html/template"

	"git.sr.ht/~bouncepaw/betula/types"
)

type (
	Repository interface {
		MetaRepository

		GetLoggingSettings(context.Context) (LoggingSettings, error)
		SetLoggingSettings(context.Context, LoggingSettings) error
	}

	MetaRepository interface {
		// MetaEntry* read a single BetulaMeta value. They return the zero value
		// (an invalid sql.Null*, an empty string, a nil slice) when the key is
		// absent. These are differently typed variants of one query because Go
		// interfaces cannot carry generic methods.
		MetaEntryNullString(ctx context.Context, key BetulaMetaKey) (sql.NullString, error)
		MetaEntryNullInt64(ctx context.Context, key BetulaMetaKey) (sql.NullInt64, error)
		MetaEntryString(ctx context.Context, key BetulaMetaKey) (string, error)
		MetaEntryBytes(ctx context.Context, key BetulaMetaKey) ([]byte, error)

		// SetMetaEntry* write a single BetulaMeta value. Differently typed
		// variants for the same reason as the readers above.
		SetMetaEntryString(ctx context.Context, key BetulaMetaKey, val string) error
		SetMetaEntryUint(ctx context.Context, key BetulaMetaKey, val uint) error
		SetMetaEntryBool(ctx context.Context, key BetulaMetaKey, val bool) error
	}
	BookmarkCounter interface {
		BookmarkCount(ctx context.Context, authorized bool) (uint, error)
	}
	Service interface {
		Current() Snapshot
		// Reload reads all settings from the db.
		Reload(ctx context.Context) error
		SaveSettings(ctx context.Context, settings types.Settings) error
		SetPort(ctx context.Context, port uint) error

		GetLoggingSettings(context.Context) (LoggingSettings, error)
		SaveLoggingSettings(context.Context, LoggingSettings) error
		ApplyLoggingSettings(context.Context) error
	}
)

type Snapshot struct {
	types.Settings
	AdminUsername       string
	SiteDomain          string
	UserAgent           string
	SiteDescriptionHTML template.HTML
}

// OurID returns the ActivityPub ID of our actor.
func (s Snapshot) OurID() string {
	return s.SiteURL + "/@" + s.AdminUsername
}

type (
	LoggingSettings struct {
		Method   *LoggingMethod `json:"method"`
		URL      *string        `json:"url"`
		Username *string        `json:"username"`
		// Token is also reused for passwords.
		Token *string `json:"token"`
	}

	LoggingMethod string
)

const (
	LoggingMethodDefault      LoggingMethod = ""
	LoggingMethodECSNoAuth    LoggingMethod = "ECS + No Auth"
	LoggingMethodECSBasicAuth LoggingMethod = "ECS + Basic Auth"
	LoggingMethodECSBearer    LoggingMethod = "ECS + Bearer"
)
