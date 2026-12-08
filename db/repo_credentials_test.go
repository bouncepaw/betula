// SPDX-FileCopyrightText: 2023 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2026 Danila Gorelko
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package db

import (
	"database/sql"
	"testing"

	"github.com/nalgeon/be"
)

func TestCredentialsEmpty(t *testing.T) {
	InitInMemoryDB()
	name, hash, err := NewCredentialsRepo().Credentials(t.Context())
	be.Err(t, err, nil)
	be.Equal(t, name.Valid, false)
	be.Equal(t, hash.Valid, false)
}

func TestSetCredentials(t *testing.T) {
	InitInMemoryDB()
	ctx := t.Context()
	repo := NewCredentialsRepo()
	be.Err(t, repo.SetCredentials(ctx, pufferfish, tropicfish), nil)

	name, hash, err := repo.Credentials(ctx)
	be.Err(t, err, nil)
	be.Equal(t, name, sql.NullString{String: pufferfish, Valid: true})
	be.Equal(t, hash, sql.NullString{String: tropicfish, Valid: true})
}

func TestResetPassword(t *testing.T) {
	InitInMemoryDB()
	ctx := t.Context()
	repo := NewCredentialsRepo()
	be.Err(t, repo.SetCredentials(ctx, pufferfish, tropicfish), nil)
	be.Err(t, repo.ResetPassword(ctx), nil)
	name, hash, err := repo.Credentials(ctx)
	be.Err(t, err, nil)
	be.Equal(t, name, sql.NullString{String: pufferfish, Valid: true})
	be.Equal(t, hash.Valid, false)
}
