// SPDX-FileCopyrightText: 2025 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2026 Danila Gorelko
// SPDX-FileCopyrightText: 2026 Iaroslav Angliuster <https://mysh.dev>
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"encoding/json"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"

	"git.sr.ht/~bouncepaw/betula/pkg/bxstr"
	wwwports "git.sr.ht/~bouncepaw/betula/ports/www"
	"git.sr.ht/~bouncepaw/betula/settings"
	"git.sr.ht/~bouncepaw/betula/types"
)

func followNotifications(rq *http.Request) []SystemNotification {
	var notifs []SystemNotification
	if followErr := rq.FormValue("follow-err"); followErr != "" {
		notifs = append(notifs, SystemNotification{
			Category: NotificationFailure,
			Body:     template.HTML(fmt.Sprintf(`Failed to follow: %s.`, template.HTMLEscapeString(followErr))),
		})
	}
	if rq.FormValue("follow-ok") == "true" {
		notifs = append(notifs, SystemNotification{
			Category: NotificationSuccess,
			Body:     `Sent a follow request.`,
		})
	}
	if unfollowErr := rq.FormValue("unfollow-err"); unfollowErr != "" {
		notifs = append(notifs, SystemNotification{
			Category: NotificationFailure,
			Body:     template.HTML(fmt.Sprintf(`Failed to unfollow: %s.`, template.HTMLEscapeString(unfollowErr))),
		})
	}
	if rq.FormValue("unfollow-ok") == "true" {
		notifs = append(notifs, SystemNotification{
			Category: NotificationSuccess,
			Body:     `Unfollowed.`,
		})
	}
	return notifs
}

type renderedActor struct {
	types.Actor
	// Redirected here after clicking the follow button.
	Next          string
	HTMLSanitizer wwwports.HTMLSanitizer
}

func (a renderedActor) RenderedSummary() template.HTML {
	return a.HTMLSanitizer.Sanitize(template.HTML(a.Summary))
}

type dataActorList struct {
	*dataCommon

	Actors        []renderedActor
	Focus         bool
	Notifications []SystemNotification
}

// collectionStub serves empty OrderedCollection.
//
// It's better than simply returning a 404 response,
// since, for example, GoToSocial treats anything other
// than a 200 as an error and logs it as such.
// However, if we have an advertised URL and this stub,
// GoToSocial detects this as a valid account and stays silent.
//
// If other AP-enabled software behaves differently, this needs
// to be revised.
func collectionStub(w http.ResponseWriter, id string) {
	/*
		NOTE(hugmouse): Just in case I checked source code of the following software with Activity Pub integration to see if this behavior is expected and the results are:

		* Mastodon: checks for totalItems field being present before setting counters, but absence doesn't result in error
		* Pleroma: just reports 0
		* GoToSocial: ignores, skips updates. After this update I think followers value in there might be stuck on the previous counter
		* Friendica: checks for totalItems, does not update if absent (similarly to GoToSocial)
		* Misskey: checks for totalItems being set, doesn't care if its missing though
		* Pixelfed: ignores totalItems
	*/
	w.Header().Set("Content-Type", types.OtherActivityType)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"@context": "https://www.w3.org/ns/activitystreams",
		"id":       id,
		"type":     "OrderedCollection",
	})
}

func getFollowersFedi(w http.ResponseWriter, rq *http.Request) {
	collectionStub(w, settings.SiteURL()+"/followers")
}

func getFollowingFedi(w http.ResponseWriter, rq *http.Request) {
	collectionStub(w, settings.SiteURL()+"/following")
}

func getFollowersWeb(w http.ResponseWriter, rq *http.Request) {
	actors, err := ctrl.RepoActor.GetFollowers(rq.Context())
	if err != nil {
		slog.Error("Failed to get followers", "err", err)
		handlerBadRequest(w, rq)
		return
	}

	renderedActors := make([]renderedActor, len(actors))
	for i, actor := range actors {
		renderedActors[i] = renderedActor{
			Actor: actor,
			Next:  "/followers#" + url.PathEscape(actor.Acct()),
		}
	}

	templateExec(w, rq, templateFollowers, dataActorList{
		dataCommon:    emptyCommon(),
		Actors:        renderedActors,
		Notifications: followNotifications(rq),
	})
}

func getFollowingWeb(w http.ResponseWriter, rq *http.Request) {
	actors, err := ctrl.RepoActor.GetFollowing(rq.Context())
	if err != nil {
		slog.Error("Failed to get following", "err", err)
		handlerBadRequest(w, rq)
		return
	}

	renderedActors := make([]renderedActor, len(actors))
	for i, actor := range actors {
		renderedActors[i] = renderedActor{
			Actor: actor,
			Next:  "/following#" + url.PathEscape(actor.Acct()),
		}
	}

	templateExec(w, rq, templateFollowing, dataActorList{
		dataCommon:    emptyCommon(),
		Actors:        renderedActors,
		Focus:         rq.FormValue("focus") == "true",
		Notifications: followNotifications(rq),
	})
}

// postUnfollow is similar to postFollow excepts it's unfollow and @user@domain only.
func postUnfollow(w http.ResponseWriter, rq *http.Request) {
	var (
		nickname = rq.FormValue("account")
		next     = rq.FormValue("next")
	)
	slog.Info("Next", "next", next)

	if nickname == "" || next == "" {
		slog.Warn("/unfollow: required parameters were not passed")
		handlerNotFound(w, rq)
		return
	}

	err := ctrl.SvcFollow.Unfollow(rq.Context(), nickname)
	if err != nil {
		slog.Error("/unfollow: failed to unfollow", "nickname", nickname, "err", err)
		next = bxstr.ValidURLWithQuery(next, map[string]string{
			"unfollow-err": err.Error(),
		})
	} else {
		slog.Info("/unfollow: unfollowed successfully", "nickname", nickname)
		next = bxstr.ValidURLWithQuery(next, map[string]string{
			"unfollow-ok": "true",
		})
	}
	slog.Info("Next", "next", next)

	http.Redirect(w, rq, next, http.StatusSeeOther)
}

// postFollow follows the account specified and redirects to next with a notification.
// Both parameters are required.
//
//	/follow?account=@bouncepaw@links.bouncepaw.com&next=/@bouncepaw@links.bouncepaw.com
func postFollow(w http.ResponseWriter, rq *http.Request) {
	var (
		account  = rq.FormValue("account")
		next     = rq.FormValue("next")
		fromForm = rq.FormValue("follow-form") == "true"
	)
	slog.Info("Next", "next", next)

	if account == "" || next == "" {
		slog.Warn("/follow: required parameters were not passed")
		handlerNotFound(w, rq)
		return
	}

	acct, err := ctrl.SvcFollow.Follow(rq.Context(), account)
	switch {
	case err != nil:
		slog.Error("/follow: failed to follow", "account", account, "err", err)
		next = bxstr.ValidURLWithQuery(next, map[string]string{
			"follow-err": err.Error(),
		})
	case fromForm:
		// The follow form does not know the actor's acct in advance.
		// Special case. On success, we send the user to the resolved actor's profile.
		slog.Info("/follow: followed successfully from the form", "account", account, "acct", acct)
		next = bxstr.ValidURLWithQuery("/"+acct, map[string]string{
			"follow-ok": "true",
		})
	default:
		slog.Info("/follow: followed successfully", "account", account)
		next = bxstr.ValidURLWithQuery(next, map[string]string{
			"follow-ok": "true",
		})
	}
	slog.Info("Next", "next", next)

	http.Redirect(w, rq, next, http.StatusSeeOther)
}
