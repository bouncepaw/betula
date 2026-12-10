// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package imexsvc

import (
	"io"
	"iter"
	"time"

	imexports "git.sr.ht/~bouncepaw/betula/ports/imex"
	likingports "git.sr.ht/~bouncepaw/betula/ports/liking"
	settingsports "git.sr.ht/~bouncepaw/betula/ports/settings"
	wwwports "git.sr.ht/~bouncepaw/betula/ports/www"
	"git.sr.ht/~bouncepaw/betula/svc/imex/internal/exporters"
	"git.sr.ht/~bouncepaw/betula/svc/imex/internal/importers"
	"git.sr.ht/~bouncepaw/betula/types"
)

type (
	Service struct {
		importers []importer
		exporters map[imexports.ExportFormat]exporter
		bmRepo    likingports.LocalBookmarkRepository
		www       wwwports.WorldWideWeb
	}
	importer interface {
		Probe(io.ReadSeeker) (bool, error)
		Import(io.Reader) (iter.Seq2[types.Bookmark, error], error)
	}
	exporter interface {
		Export(iter.Seq[types.Bookmark], io.Writer, time.Time) error
	}
)

var _ imexports.Service = &Service{}

func New(
	bmRepo likingports.LocalBookmarkRepository,
	www wwwports.WorldWideWeb,
	settings func() settingsports.Snapshot,
) *Service {
	return &Service{
		bmRepo: bmRepo,
		www:    www,
		importers: []importer{
			importers.NewNetscapeImporter(),
			importers.NewPinboardImporter(),
			importers.NewRaindropImporter(),
			importers.NewPlainImporter(10, www), // Fallback format, always matches.
		},
		exporters: map[imexports.ExportFormat]exporter{
			imexports.ExportFormatNetscape: exporters.NewNetscapeExporter(settings),
			imexports.ExportFormatPinboard: exporters.NewPinboardExporter(),
			imexports.ExportFormatRaindrop: exporters.NewRaindropExporter(),
		},
	}
}
