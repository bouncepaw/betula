// SPDX-FileCopyrightText: 2024 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2024 arne
// SPDX-FileCopyrightText: 2026 Danila Gorelko
//
// SPDX-License-Identifier: AGPL-3.0-only

package fediverse

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"

	"git.sr.ht/~bouncepaw/betula/pkg/bxstr"
	settingshim "git.sr.ht/~bouncepaw/betula/svc/settings/legacyshim"
)

// Deprecated: Use the new stuff.

// https://docs.joinmastodon.org/spec/webfinger/

type webfingerDocument struct {
	Links []struct {
		Rel  string `json:"rel"`
		Type string `json:"type"`
		Href string `json:"href"`
	} `json:"links"`
}

func requestIdByWebFingerAcct(user, host string) (id string, err error) {
	requestURL := fmt.Sprintf("https://%s/.well-known/webfinger?resource=acct:%s@%s", host, user, host)
	req, err := http.NewRequest(http.MethodGet, requestURL, nil)
	if err != nil {
		slog.Error("Failed to construct WebFinger request", "url", requestURL, "err", err)
		return "", err
	}

	req.Header.Set("User-Agent", settingshim.UserAgent())
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	obj := webfingerDocument{}
	if err = json.Unmarshal(data, &obj); err != nil {
		return "", err
	}

	for _, link := range obj.Links {
		if link.Rel == "self" && link.Type == "application/activity+json" && bxstr.IsValidURL(link.Href) {
			// Found what we were looking for
			return link.Href, nil
		}
	}

	// Mistakes happen
	return "", nil
}
