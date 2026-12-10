// SPDX-FileCopyrightText: 2023 Danila Gorelko
// SPDX-FileCopyrightText: 2023 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2023 ninedraft
// SPDX-FileCopyrightText: 2024 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2024 arne
// SPDX-FileCopyrightText: 2025 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2026 Danila Gorelko
// SPDX-FileCopyrightText: 2026 Iaroslav Angliuster <https://mysh.dev>
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

// Package settingssvc handles the settings service.
package settingssvc

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html"
	"html/template"
	"log/slog"
	"net/url"
	"os"
	"sync/atomic"

	"git.sr.ht/~bouncepaw/betula/pkg/bxstr"
	"git.sr.ht/~bouncepaw/betula/pkg/ecs"
	"git.sr.ht/~bouncepaw/betula/pkg/myco"
	settingsports "git.sr.ht/~bouncepaw/betula/ports/settings"
	"git.sr.ht/~bouncepaw/betula/types"
)

const defaultHost = "0.0.0.0"
const biggestPort = 65535
const defaultPort = 1738

type Service struct {
	repo      settingsports.Repository
	bookmarks settingsports.BookmarkCounter
	version   string
	current   atomic.Pointer[settingsports.Snapshot]
}

var _ settingsports.Service = (*Service)(nil)

func New(
	repo settingsports.Repository,
	bookmarks settingsports.BookmarkCounter,
	version string,
) *Service {
	svc := &Service{
		repo:      repo,
		bookmarks: bookmarks,
		version:   version,
	}
	svc.current.Store(&settingsports.Snapshot{})
	return svc
}

func read[T any](
	ctx context.Context,
	errp *error,
	get func(context.Context, settingsports.BetulaMetaKey) (T, error),
	key settingsports.BetulaMetaKey,
) T {
	val, err := get(ctx, key)
	if err != nil && *errp == nil {
		*errp = fmt.Errorf("failed to read setting %q: %w", key, err)
	}
	return val
}

// If the port is ok, return it. Otherwise, return the default port.
func (svc *Service) validatePortFromDB(ctx context.Context, port sql.NullInt64) uint {
	if port.Valid && port.Int64 > 0 && port.Int64 <= biggestPort {
		return uint(port.Int64)
	}

	count, _ := svc.bookmarks.BookmarkCount(ctx, true)
	if port.Valid && count > 0 {
		slog.Warn("Invalid network port from DB, using default", "port", port.Int64, "default", defaultPort)
	}

	return defaultPort
}

func (svc *Service) validateHostFromDB(ctx context.Context, addr sql.NullString) string {
	if addr.Valid && addr.String != "" {
		return addr.String
	}

	count, _ := svc.bookmarks.BookmarkCount(ctx, true)
	if addr.Valid && count > 0 {
		slog.Warn("Invalid network host from DB, using default", "host", addr.String, "default", defaultHost)
	}

	return defaultHost
}

func validatePortFromWeb(port uint) uint {
	if port == 0 || port > biggestPort {
		slog.Warn("Invalid network port from web, using default", "port", port, "default", defaultPort)
		return defaultPort
	}
	return port
}

func (svc *Service) Reload(ctx context.Context) error {
	var err error
	var (
		adminUsername          = read(ctx, &err, svc.repo.MetaEntryNullString, settingsports.BetulaMetaAdminUsername)
		unvalidatedNetworkHost = read(ctx, &err, svc.repo.MetaEntryNullString, settingsports.BetulaMetaNetworkHost)
		unvalidatedNetworkPort = read(ctx, &err, svc.repo.MetaEntryNullInt64, settingsports.BetulaMetaNetworkPort)
		siteName               = read(ctx, &err, svc.repo.MetaEntryNullString, settingsports.BetulaMetaSiteName)
		siteTitle              = read(ctx, &err, svc.repo.MetaEntryNullString, settingsports.BetulaMetaSiteTitle)
		siteDescription        = read(ctx, &err, svc.repo.MetaEntryNullString, settingsports.BetulaMetaSiteDescription)
		siteURL                = read(ctx, &err, svc.repo.MetaEntryNullString, settingsports.BetulaMetaSiteURL)
		enableFederation       = read(ctx, &err, svc.repo.MetaEntryNullInt64, settingsports.BetulaMetaEnableFederation)

		c settingsports.Snapshot
	)
	// In most cases, you would need the sql.Null* types to handle
	// the case when there is no entry for the setting. For these
	// particular settings, we are perfectly fine with it just
	// returning "" when it is not present.
	c.CustomCSS = read(ctx, &err, svc.repo.MetaEntryString, settingsports.BetulaMetaCustomCSS)
	c.PublicCustomJS = read(ctx, &err, svc.repo.MetaEntryString, settingsports.BetulaMetaPublicCustomJS)
	c.PrivateCustomJS = read(ctx, &err, svc.repo.MetaEntryString, settingsports.BetulaMetaPrivateCustomJS)
	if err != nil {
		return err
	}

	c.AdminUsername = adminUsername.String
	c.NetworkHost = svc.validateHostFromDB(ctx, unvalidatedNetworkHost)
	c.NetworkPort = svc.validatePortFromDB(ctx, unvalidatedNetworkPort)

	if siteName.Valid && siteName.String != "" {
		c.SiteName = siteName.String
	} else {
		c.SiteName = "Betula"
	}

	if siteTitle.Valid && siteTitle.String != "" {
		c.SiteTitle = template.HTML(siteTitle.String)
	} else {
		c.SiteTitle = template.HTML(html.EscapeString(c.SiteName))
	}

	if siteDescription.Valid && siteDescription.String != "" {
		c.SiteDescriptionMycomarkup = siteDescription.String
		c.SiteDescriptionHTML = myco.MarkupToHTML(siteDescription.String)
	}

	if !siteURL.Valid {
		c.SiteURL = fmt.Sprintf("http://localhost:%d", c.NetworkPort)
	} else {
		addr, err := url.ParseRequestURI(siteURL.String)
		if err != nil || addr.Path != "" {
			c.SiteURL = fmt.Sprintf("http://localhost:%d", c.NetworkPort)
		} else {
			c.SiteURL = siteURL.String
		}
	}

	c.FederationEnabled = !enableFederation.Valid || enableFederation.Int64 != 0
	c.SiteDomain = bxstr.MustParseURL(c.SiteURL).Host
	c.UserAgent = fmt.Sprintf("Betula; %s; Bot", c.SiteDomain)

	svc.current.Store(&c)
	return nil
}

func (svc *Service) Current() settingsports.Snapshot {
	return *svc.current.Load()
}

func (svc *Service) SaveSettings(ctx context.Context, settings types.Settings) error {
	if settings.SiteName == "" {
		settings.SiteName = "Betula"
	}
	err := errors.Join(
		svc.repo.SetMetaEntryString(ctx, settingsports.BetulaMetaNetworkHost, settings.NetworkHost),
		svc.repo.SetMetaEntryUint(ctx, settingsports.BetulaMetaNetworkPort, validatePortFromWeb(settings.NetworkPort)),
		svc.repo.SetMetaEntryString(ctx, settingsports.BetulaMetaSiteName, settings.SiteName),
		svc.repo.SetMetaEntryString(ctx, settingsports.BetulaMetaSiteTitle, string(settings.SiteTitle)),
		svc.repo.SetMetaEntryString(ctx, settingsports.BetulaMetaSiteDescription, settings.SiteDescriptionMycomarkup),
		svc.repo.SetMetaEntryString(ctx, settingsports.BetulaMetaSiteURL, settings.SiteURL),
		svc.repo.SetMetaEntryString(ctx, settingsports.BetulaMetaCustomCSS, settings.CustomCSS),
		svc.repo.SetMetaEntryBool(ctx, settingsports.BetulaMetaEnableFederation, settings.FederationEnabled),
		svc.repo.SetMetaEntryString(ctx, settingsports.BetulaMetaPublicCustomJS, settings.PublicCustomJS),
		svc.repo.SetMetaEntryString(ctx, settingsports.BetulaMetaPrivateCustomJS, settings.PrivateCustomJS),
	)
	if err != nil {
		return fmt.Errorf("failed to save settings: %w", err)
	}
	return svc.Reload(ctx)
}

func (svc *Service) SetPort(ctx context.Context, port uint) error { // port must != 0
	if err := svc.repo.SetMetaEntryUint(ctx, settingsports.BetulaMetaNetworkPort, port); err != nil {
		return fmt.Errorf("failed to save port: %w", err)
	}
	return svc.Reload(ctx)
}

func (svc *Service) GetLoggingSettings(ctx context.Context) (settingsports.LoggingSettings, error) {
	return svc.repo.GetLoggingSettings(ctx)
}

func (svc *Service) SaveLoggingSettings(ctx context.Context, ls settingsports.LoggingSettings) error {
	if err := svc.repo.SetLoggingSettings(ctx, ls); err != nil {
		return fmt.Errorf("failed to save logging settings: %w", err)
	}
	return svc.ApplyLoggingSettings(ctx)
}

func (svc *Service) ApplyLoggingSettings(ctx context.Context) error {
	logger, err := svc.newLogger(ctx)
	if err != nil {
		return fmt.Errorf("failed to create logger: %w", err)
	}
	slog.SetDefault(logger.With("app", "betula", "domain", svc.Current().SiteDomain))
	slog.Info("Hello Betula!", "version", svc.version)
	return nil
}

func (svc *Service) newLogger(ctx context.Context) (*slog.Logger, error) {
	ls, err := svc.repo.GetLoggingSettings(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get logging settings: %w", err)
	}

	method := settingsports.LoggingMethodDefault
	if ls.Method != nil {
		method = *ls.Method
	}

	switch method {
	case settingsports.LoggingMethodDefault:
		return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
			Level: slog.LevelDebug,
		})), nil

	case settingsports.LoggingMethodECSNoAuth:
		if ls.URL == nil {
			return nil, fmt.Errorf("%q requires url", method)
		}
		return ecs.NewNoAuthLogger(*ls.URL), nil

	case settingsports.LoggingMethodECSBasicAuth:
		if ls.URL == nil || ls.Username == nil || ls.Token == nil {
			return nil, fmt.Errorf("%q requires url, username, and token", method)
		}
		return ecs.NewBasicAuthLogger(*ls.URL, *ls.Username, *ls.Token), nil

	case settingsports.LoggingMethodECSBearer:
		if ls.URL == nil || ls.Token == nil {
			return nil, fmt.Errorf("%q requires url and token", method)
		}
		return ecs.NewBearerLogger(*ls.URL, *ls.Token), nil

	default:
		return nil, fmt.Errorf("unknown logging method: %q", method)
	}
}
