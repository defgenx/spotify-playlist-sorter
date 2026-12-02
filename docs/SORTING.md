# Sorting

How a sort plan is computed and executed. Code: `backend/internal/planner` (pure, unit-tested),
`backend/internal/service/{library,sorter,executor}.go`.

## Guarantees

- **One playlist per song.** After execution every track in the pool is in exactly one playlist the
  app manages. Cross-playlist duplicates are removed, and repeats inside a playlist are collapsed to a
  single copy.
- **No track is lost.** A track is only removed from a playlist after its add to the target playlist
  succeeded. A playlist is deleted only when the plan leaves it empty, it holds no local files or podcast
  episodes (which cannot be moved), and none of its moves failed.
- **Only owned playlists are modified,** and only those in scope (see below). Playlists you follow and
  playlists you mark as kept are never changed.
- **Deterministic.** The same library and options always produce the same plan.

## Scope and pool

The **scope** is the set of playlists the plan may change:

- every playlist you own whose description carries `[Managed by SpotifyPlaylistSorter]`;
- every owned playlist you selected for **rework** (`reworkPlaylistIds`, chosen on the Playlists page);
- with `reworkAll`, every playlist you own.

**Kept** playlists (`keepPlaylistIds`) are removed from the scope whatever the other options say, so
`reworkAll` plus a keep list means "keep only Liked Songs and these playlists": every other owned
playlist is emptied into the genre playlists and deleted, unless it is adopted as one of them.

The **pool** is the set of distinct tracks being sorted: Liked Songs (unless `includeLikedSongs` is
false) plus every track of every scope playlist, minus the tracks of kept playlists. Including managed
playlists' tracks means songs you unliked are re-sorted rather than silently left behind. A kept
playlist counts as its songs' one playlist: they are not added to a genre playlist, and copies of them
in scope playlists are removed.

## Buckets

Each pool track gets one **bucket** — the playlist it should end up in:

1. Its primary genre: the genre with the highest score across its artists (primary artist counts
   double); ties prefer a specific genre over an umbrella one (`pop`, `rock`, …), then the first listed.
   Tracks whose artists have no genre go to the fallback bucket **Other**.
2. If its genre family is in `enabledGroups` (e.g. `Rock`), the family replaces the genre.
3. Folding, until the constraints hold:
   - `minTracksPerPlaylist`: any bucket smaller than this is folded;
   - `maxPlaylists`: the smallest bucket is folded while there are more buckets than allowed.

   Folding a sub-genre merges it into its family (`garage rock` → `Rock`). Folding a family first
   absorbs its remaining sub-genres, and only a family with none left falls into **Other**. This keeps a
   large family together instead of dumping it into Other piecemeal. Other itself is never folded, so
   `maxPlaylists: 1` puts everything in Other.

Buckets in `excludedBuckets` (by final name) are skipped: their tracks stay exactly where they are, and
they do not count toward `maxPlaylists`.

## Target playlist per bucket

In order of preference:

1. **A managed playlist for that genre.** Its genre is read from the `[genre:…]` marker in its
   description, or from its name for playlists created before the marker existed. When several managed
   playlists claim one genre, the largest is kept and the others are emptied and deleted.
2. **An adopted rework playlist** — one whose name matches the bucket, or more than half of whose tracks
   fall in the bucket. Adoption keeps the playlist (its name, cover and followers) and adds the managed
   tags to its description so later runs recognise it. Each playlist is adopted at most once.
3. **A new playlist**, named after the bucket.

Scope playlists that end up as no bucket's target are emptied and deleted.

## Execution order

`create → adopt (retag description) → add → remove → collapse duplicates → delete`.

Adds run before removes so a moved track always exists somewhere. Collapsing removes every copy of a
repeated track and adds one back, because the Spotify API removes all occurrences at once.

## Caching

- The library (liked songs, playlists, loaded playlist tracks) is cached per user for 10 minutes;
  `refresh: true` on a plan or `?refresh=true` on analysis bypasses it. Executing a plan invalidates it.
- Artist genres are cached for the process lifetime and shared across users.
- `POST /api/sort/plan` stores the plan; `POST /api/sort/execute` runs that exact plan by `planId`
  (valid 30 minutes, single use). A plan reflects the library when it was fetched: edits made in
  Spotify after that are not seen until the next refresh.
