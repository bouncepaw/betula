// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package assembly

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"

	"git.sr.ht/~bouncepaw/betula/pkg/bxstr"
	apports "git.sr.ht/~bouncepaw/betula/ports/activitypub"
)

func (asm *Assembler) NewLike(likedObjectID, recipientID string) (json.RawMessage, error) {
	likeID, err := asm.likeID(likedObjectID)
	if err != nil {
		return nil, err
	}
	activity := apports.Dict{
		"@context": atContext,
		"id":       likeID,
		"type":     "Like",
		"actor":    asm.actor(),
		"object":   likedObjectID,
		"to":       recipientID,
	}
	return json.Marshal(activity)
}

func (asm *Assembler) NewUndoLike(likedObjectID, recipientID string) (json.RawMessage, error) {
	likeID, err := asm.likeID(likedObjectID)
	if err != nil {
		return nil, err
	}
	undoID, err := url.JoinPath(asm.settings().SiteURL, "temp", bxstr.RandomWhatever())
	if err != nil {
		return nil, fmt.Errorf("failed to make Undo{Like} id: %w", err)
	}
	activity := apports.Dict{
		"@context": atContext,
		"id":       undoID,
		"type":     "Undo",
		"actor":    asm.actor(),
		"to":       recipientID,
		"object": apports.Dict{
			"actor":  asm.actor(),
			"id":     likeID,
			"object": likedObjectID,
			"to":     recipientID,
			"type":   "Like",
		},
	}
	return json.Marshal(activity)
}

func (asm *Assembler) likeID(likedObjectID string) (string, error) {
	encID := base64.URLEncoding.EncodeToString([]byte(likedObjectID))
	id, err := url.JoinPath(asm.settings().SiteURL, "likes", encID)
	if err != nil {
		return "", fmt.Errorf("failed to make Like id: %w", err)
	}
	return id, nil
}
