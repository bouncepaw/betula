// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package db

import (
	"context"
	"database/sql"

	apports "git.sr.ht/~bouncepaw/betula/ports/activitypub"
	remotebookmarksports "git.sr.ht/~bouncepaw/betula/ports/remotebookmarks"
	"git.sr.ht/~bouncepaw/betula/types"
)

type RepoRemoteBookmarks struct {
}

var (
	_ apports.RemoteBookmarkRepository              = &RepoRemoteBookmarks{}
	_ remotebookmarksports.RemoteBookmarkRepository = &RepoRemoteBookmarks{}
)

func NewRemoteBookmarkRepo() *RepoRemoteBookmarks {
	return &RepoRemoteBookmarks{}
}

func (repo *RepoRemoteBookmarks) Exists(bookmarkID string) (bool, error) {
	row := db.QueryRow(
		`select exists(select 1 from Timeline where ID = ?)`,
		bookmarkID,
	)
	var exists bool
	err := row.Scan(&exists)
	return exists, err
}

func (repo *RepoRemoteBookmarks) GetActorIDFor(bookmarkID string) (string, error) {
	row := db.QueryRow(
		`select ActorID from Timeline where ID = ?`,
		bookmarkID)
	var actorID string
	err := row.Scan(&actorID)
	return actorID, err
}

func (repo *RepoRemoteBookmarks) GetRemoteBookmarkByID(bookmarkID string) (types.RemoteBookmark, bool) {
	row := db.QueryRow(`
select ID, RemarkedID, ActorID, BookmarkTitle, HTML, Source, SourceType, PublishedAt, UpdatedAt, BookmarkedURL, WebURL
from Timeline
where ID = ?`, bookmarkID)

	var (
		b          types.RemoteBookmark
		sourceType sql.NullString
	)
	if err := row.Scan(&b.ID, &b.RemarkedID, &b.ActorID, &b.Title, &b.DescriptionHTML, &b.Source, &sourceType, &b.PublishedAt, &b.UpdatedAt, &b.URL, &b.WebURL); err != nil {
		return types.RemoteBookmark{}, false
	}
	b.SourceType = types.SourceTypeFromDB(sourceType)
	return b, true
}

func (repo *RepoRemoteBookmarks) Delete(ctx context.Context, bookmarkID, actorID string) error {
	_, err := db.ExecContext(ctx, `delete from Timeline where ID = ? and ActorID = ?`, bookmarkID, actorID)
	return err
}

// TODO: port old queries to this repo
// https://codeberg.org/bouncepaw/betula/issues/138

func (repo *RepoRemoteBookmarks) GetRemoteBookmarksBy(authorID string, page uint) (bookmarks []types.RemoteBookmark, total uint) {
	total = querySingleValue[uint](`select count(ID) from Timeline where ActorID = ?`, authorID)

	rows := mustQuery(`
select ID, RemarkedID, ActorID, BookmarkTitle, HTML, Source, SourceType, PublishedAt, UpdatedAt, BookmarkedURL, WebURL
from Timeline
where ActorID = ?
order by PublishedAt desc
limit ?
offset (? * (? - 1))
`, authorID, types.BookmarksPerPage, types.BookmarksPerPage, page) // same paging for local bookmarks

	for rows.Next() {
		var (
			b          types.RemoteBookmark
			sourceType sql.NullString
		)
		mustScan(rows, &b.ID, &b.RemarkedID, &b.ActorID, &b.Title, &b.DescriptionHTML, &b.Source, &sourceType, &b.PublishedAt, &b.UpdatedAt, &b.URL, &b.WebURL)
		b.SourceType = types.SourceTypeFromDB(sourceType)
		bookmarks = append(bookmarks, b)
	}

	// huh up to 64 additional queries??
	for i := range bookmarks {
		rows = mustQuery(`select Name from RemoteTags where BookmarkID = ?`, bookmarks[i].ID)
		for rows.Next() {
			var tag types.Tag
			mustScan(rows, &tag.Name)
			bookmarks[i].Tags = append(bookmarks[i].Tags, tag)
		}
	}

	return
}

func (repo *RepoRemoteBookmarks) GetRemoteBookmarks(page uint) (bookmarks []types.RemoteBookmark, total uint) {
	total = querySingleValue[uint](`
select count(RB.ID)
from Timeline RB
inner join Following F on RB.ActorID = F.ActorID
where F.AcceptedStatus = 1`)

	rows := mustQuery(`
select RB.ID, RB.RemarkedID, RB.ActorID, RB.BookmarkTitle, RB.HTML, RB.Source, RB.SourceType, RB.PublishedAt, RB.UpdatedAt, RB.BookmarkedURL, RB.WebURL
from Timeline RB
inner join Following F on RB.ActorID = F.ActorID
where F.AcceptedStatus = 1
order by RB.PublishedAt desc
limit ?
offset (? * (? - 1))
`, types.BookmarksPerPage, types.BookmarksPerPage, page) // same paging for local bookmarks

	for rows.Next() {
		var (
			b          types.RemoteBookmark
			sourceType sql.NullString
		)
		mustScan(rows, &b.ID, &b.RemarkedID, &b.ActorID, &b.Title, &b.DescriptionHTML, &b.Source, &sourceType, &b.PublishedAt, &b.UpdatedAt, &b.URL, &b.WebURL)
		b.SourceType = types.SourceTypeFromDB(sourceType)
		bookmarks = append(bookmarks, b)
	}

	// huh up to 64 additional queries??
	for i := range bookmarks {
		rows = mustQuery(`select Name from RemoteTags where BookmarkID = ?`, bookmarks[i].ID)
		for rows.Next() {
			var tag types.Tag
			mustScan(rows, &tag.Name)
			bookmarks[i].Tags = append(bookmarks[i].Tags, tag)
		}
	}

	return
}

func (repo *RepoRemoteBookmarks) InsertRemoteBookmark(b types.RemoteBookmark) {
	mustExec(`
insert into Timeline
    (ID, RemarkedID, ActorID, BookmarkTitle, BookmarkedURL, WebURL, HTML, Source, SourceType, PublishedAt, UpdatedAt, Activity)
values
	(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, null, ?)
on conflict do nothing`,
		b.ID, b.RemarkedID, b.ActorID, b.Title, b.URL, b.WebURL, b.DescriptionHTML, b.Source, b.SourceType.ToDB(), b.PublishedAt, b.Activity)

	for _, tag := range b.Tags {
		mustExec(`insert or replace into RemoteTags (Name, BookmarkID) values (?, ?)`, tag.Name, b.ID)
	}
}

func (repo *RepoRemoteBookmarks) UpdateRemoteBookmark(b types.RemoteBookmark) {
	// Only own bookmarks can be updated. Ownership can't be changed this way. Publishing date too. The id remains.
	mustExec(`
update Timeline
set BookmarkTitle = ?, HTML = ?, Source = ?, SourceType = ?, UpdatedAt = ?, Activity = ?, BookmarkedURL = ?, WebURL = ?
where ID = ?`,
		b.Title, b.DescriptionHTML, b.Source, b.SourceType.ToDB(), b.UpdatedAt, b.Activity, b.URL, b.WebURL, b.ID)

	mustExec(`delete from RemoteTags where BookmarkID = ?`, b.ID)

	for _, tag := range b.Tags {
		mustExec(`insert or replace into RemoteTags (Name, BookmarkID) values (?, ?)`, tag.Name, b.ID)
	}
}
