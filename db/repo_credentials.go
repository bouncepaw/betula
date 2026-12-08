// SPDX-FileCopyrightText: 2026 Danila Gorelko
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package db

import (
	"context"
	"database/sql"

	authports "git.sr.ht/~bouncepaw/betula/ports/auth"
	settingsports "git.sr.ht/~bouncepaw/betula/ports/settings"
)

type CredentialsRepo struct {
}

var _ authports.CredentialsRepository = (*CredentialsRepo)(nil)

func NewCredentialsRepo() *CredentialsRepo {
	return &CredentialsRepo{}
}

func (repo *CredentialsRepo) Credentials(ctx context.Context) (name, hash sql.NullString, err error) {
	name, err = metaEntry[sql.NullString](ctx, settingsports.BetulaMetaAdminUsername)
	if err != nil {
		return
	}
	hash, err = metaEntry[sql.NullString](ctx, settingsports.BetulaMetaAdminPasswordHash)
	return
}

func (repo *CredentialsRepo) SetCredentials(ctx context.Context, name, hash string) error {
	_, err := db.ExecContext(ctx, `
insert or replace into BetulaMeta (Key, Value) values
	(?, ?),
	(?, ?);
`,
		settingsports.BetulaMetaAdminUsername, name,
		settingsports.BetulaMetaAdminPasswordHash, hash,
	)
	return err
}

func (repo *CredentialsRepo) ResetPassword(ctx context.Context) error {
	_, err := db.ExecContext(ctx, `
delete from BetulaMeta where Key = ?;
`,
		settingsports.BetulaMetaAdminPasswordHash,
	)
	return err
}
