// SPDX-FileCopyrightText: 2024 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2026 Danila Gorelko
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package parsing

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"html/template"
	"slices"
	"strconv"
	"strings"

	"git.sr.ht/~bouncepaw/betula/pkg/bxstr"
	apports "git.sr.ht/~bouncepaw/betula/ports/activitypub"
	settingsports "git.sr.ht/~bouncepaw/betula/ports/settings"
	"git.sr.ht/~bouncepaw/betula/types"
)

type NoteParser struct {
	settings func() settingsports.Snapshot
}

var _ apports.NoteParser = (*NoteParser)(nil)

func NewNoteParser(settings func() settingsports.Snapshot) *NoteParser {
	return &NoteParser{
		settings: settings,
	}
}

func (p *NoteParser) BookmarkFromNote(object apports.Dict) (note *types.RemoteBookmark, err error) {
	if typ := getString(object, "type"); typ != "Note" && typ != "Page" && typ != "Article" {
		return nil, ErrNotNote
	}
	bookmark := types.RemoteBookmark{
		// Required fields
		ID:              getString(object, "id"),
		ActorID:         cmp.Or(getString(object, "actor"), getString(object, "attributedTo")),
		Title:           getString(object, "name"),
		DescriptionHTML: template.HTML(getString(object, "content")),
		PublishedAt:     getTime(object, "published"),

		// Optional fields
		RemarkedID: bxstr.NullStringFromString(getString(object, "quote")),
		UpdatedAt:  bxstr.NullStringFromString(getTime(object, "updated")),
		Source:     sql.NullString{},
		Tags:       nil,
	}

	// The web representation of the note, if any. Falls back to ID downstream.
	if webURL := getString(object, "url"); bxstr.IsValidURL(webURL) {
		bookmark.WebURL = sql.NullString{
			String: webURL,
			Valid:  true,
		}
	}

	// Grabbing URL
	attachments, ok := object["attachment"].([]any)
	if ok {
		for _, rawamnt := range attachments {
			amnt, ok := rawamnt.(apports.Dict)
			if !ok {
				continue
			}
			if getString(amnt, "type") == "Link" {
				if href := getString(amnt, "href"); bxstr.IsValidURL(href) {
					bookmark.URL = href
					break
				}
			}
		}
	}

	// Lie detector
	if !bxstr.SameHost(bookmark.ActorID, bookmark.ID) {
		return nil, ErrHostMismatch
	}

	// Verify required fields.
	mustBeNonEmpty := []string{bookmark.ID, bookmark.ActorID, bookmark.PublishedAt}
	if slices.Contains(mustBeNonEmpty, "") {
		return nil, ErrEmptyField
	}

	// Grabbing the source text
	source, ok := object["source"].(apports.Dict)
	if ok {
		switch types.SourceType(getString(source, "mediaType")) {
		case types.SourceMycomarkup:
			bookmark.SourceType = types.SourceMycomarkup
			bookmark.Source = sql.NullString{String: getString(source, "content"), Valid: true}
		case types.SourcePlainText:
			bookmark.SourceType = types.SourcePlainText
			bookmark.Source = sql.NullString{String: getString(source, "content"), Valid: true}
		}
	}

	// Collecting tags
	tags, ok := object["tag"].([]any)
	for _, anytag := range tags {
		tag, ok := anytag.(apports.Dict)
		if !ok {
			continue
		}
		typ := getString(tag, "type")
		if typ != "Hashtag" {
			continue
		}

		name := strings.TrimPrefix(getString(tag, "name"), "#")
		bookmark.Tags = append(bookmark.Tags, types.Tag{
			Name: name,
			// Rest of struct not needed
		})
	}

	if !bookmark.IsRegularBookmark() && !bookmark.IsRemark() {
		return nil, ErrNotBookmark
	}
	siteURL := p.settings().SiteURL
	if bookmark.RemarkedID.Valid && strings.HasPrefix(bookmark.RemarkedID.String, siteURL) {
		s := strings.TrimPrefix(bookmark.RemarkedID.String, siteURL+"/")
		_, err = strconv.Atoi(s)
		if err != nil {
			return nil, err
		}
		bookmark.RemarkedID.String = s
	}

	return &bookmark, nil
}

func (p *NoteParser) GuessCreateNote(activity apports.Dict) (report any, err error) {
	object, ok := activity["object"].(apports.Dict)
	if !ok {
		return nil, ErrNoObject
	}

	bookmark, err := p.BookmarkFromNote(object)
	if err != nil {
		return nil, err
	}
	if bookmark.ActorID != getIDSomehow(activity, "actor") {
		return nil, ErrActorMismatch
	}
	bookmark.Activity = activity["original activity"].([]byte)

	cnr := apports.CreateNoteReport{
		Bookmark: *bookmark,
	}

	if object["likes"] != nil {
		switch likesCollection := object["likes"].(type) {
		case string: // Don't care, not fetching.
		case apports.Dict: // Now we're talking!
			cnr.LikesCollection, err = collectionFromDict(likesCollection)
			if err != nil {
				return nil, err
			}
		}
	}
	return cnr, nil
}

func (p *NoteParser) GuessUpdateNote(activity apports.Dict) (report any, err error) {
	object, ok := activity["object"].(apports.Dict)
	if !ok {
		return nil, ErrNoObject
	}

	bookmark, err := p.BookmarkFromNote(object)
	if err != nil {
		return nil, err
	}
	if bookmark.ActorID != getIDSomehow(activity, "actor") {
		return nil, ErrActorMismatch
	}
	bookmark.Activity = activity["original activity"].([]byte)

	unr := apports.UpdateNoteReport{
		ActorID:  getIDSomehow(activity, "actor"),
		Bookmark: *bookmark,
	}
	if unr.ActorID == "" {
		return nil, ErrNoActor
	}

	if object["likes"] != nil {
		switch likesCollection := object["likes"].(type) {
		case string: // Don't care, not fetching.
		case apports.Dict: // Now we're talking!
			unr.LikesCollection, err = collectionFromDict(likesCollection)
			if err != nil {
				return nil, err
			}
		}
	}

	return unr, nil
}

func (p *NoteParser) GuessDeleteNote(activity apports.Dict) (report any, err error) {
	deletion := apports.DeleteNoteReport{
		ActorID:    getIDSomehow(activity, "actor"),
		BookmarkID: getIDSomehow(activity, "object"),
	}
	if !bxstr.SameHost(deletion.ActorID, deletion.BookmarkID) {
		return nil, ErrHostMismatch
	}
	return deletion, nil
}

func collectionFromDict(dict apports.Dict) (*apports.Collection, error) {
	// A bit ineffective innit.
	j, err := json.Marshal(dict)
	if err != nil {
		return nil, err
	}

	var collection apports.Collection
	err = json.Unmarshal(j, &collection)
	if err != nil {
		return nil, err
	}

	if err = collection.Valid(); err != nil {
		return nil, err
	}

	return &collection, nil
}
