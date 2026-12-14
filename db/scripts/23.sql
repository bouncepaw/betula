-- SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
--
-- SPDX-License-Identifier: AGPL-3.0-only

delete
from KnownReposts
where not exists (select 1 from Bookmarks B where B.ID = KnownReposts.PostID)
   or datetime(RepostedAt) < (select datetime(B.CreationTime) from Bookmarks B where B.ID = KnownReposts.PostID);
