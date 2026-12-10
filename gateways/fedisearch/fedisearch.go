// SPDX-FileCopyrightText: 2025 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2026 Danila Gorelko
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package fedisearchgw

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"git.sr.ht/~bouncepaw/betula/pkg/bxstr"
	apports "git.sr.ht/~bouncepaw/betula/ports/activitypub"
	fedisearchports "git.sr.ht/~bouncepaw/betula/ports/fedisearch"
	settingsports "git.sr.ht/~bouncepaw/betula/ports/settings"
)

type FediSearch struct {
	client   *http.Client
	signer   apports.Signer
	settings func() settingsports.Snapshot

	maxLoggedPayloadBytes int
}

var _ fedisearchports.Gateway = &FediSearch{}

func New(
	signer apports.Signer,
	settings func() settingsports.Snapshot,
) *FediSearch {
	return &FediSearch{
		client: &http.Client{
			Timeout: 2 * time.Second,
		},
		signer:   signer,
		settings: settings,

		maxLoggedPayloadBytes: 2048,
	}
}

func (fs *FediSearch) Query(
	ctx context.Context,
	req fedisearchports.Request,
) (fedisearchports.Response, error) {
	var theJSON, err = json.Marshal(req)
	if err != nil {
		return fedisearchports.Response{}, fmt.Errorf("failed to marshal request: %w", err)
	}

	theURL, err := url.Parse(req.To)
	if err != nil {
		return fedisearchports.Response{}, fmt.Errorf("failed to parse url %s: %w", req.To, err)
	}

	data, err := fs.postSigned(ctx, theJSON,
		fmt.Sprintf("https://%s/.well-known/betula-federated-search", theURL.Host))
	if err != nil {
		return fedisearchports.Response{}, err
	}

	slog.Info("Sent request", "req", req)

	var resp fedisearchports.Response
	err = json.Unmarshal(data, &resp)
	if err != nil {
		return fedisearchports.Response{}, fmt.Errorf("failed to unmarshal response %q: %w", bxstr.Truncate(string(data), fs.maxLoggedPayloadBytes), err)
	}

	slog.Info("Got response", "to", req.To,
		"bookmarks", len(resp.Bookmarks), "moreAvailable", resp.MoreAvailable,
		"payload", bxstr.Truncate(string(data), fs.maxLoggedPayloadBytes))

	return resp, nil
}

func (fs *FediSearch) postSigned(
	ctx context.Context,
	doc []byte,
	addr string,
) ([]byte, error) {
	rq, err := http.NewRequestWithContext(ctx, http.MethodPost, addr, bytes.NewReader(doc))
	if err != nil {
		return nil, fmt.Errorf("failed to prepare signed document request to %s: %w", addr, err)
	}

	rq.Header.Set("User-Agent", fs.settings().UserAgent)
	rq.Header.Set("Content-Type", "application/json")
	rq.Header.Set("Accept", "application/json")
	fs.signer.SignRequest(rq, doc)

	resp, err := fs.client.Do(rq)
	if err != nil {
		return nil, fmt.Errorf("failed to send signed document request to %s: %w", addr, err)
	}
	defer resp.Body.Close()

	var bodyReader = io.LimitReader(resp.Body, 1024*1024*10)
	body, err := io.ReadAll(bodyReader)
	if err != nil {
		return nil, fmt.Errorf("failed to read body from %s: %w", addr, err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("non-OK status code %d returned by %s", resp.StatusCode, addr)
	}

	return body, nil
}
