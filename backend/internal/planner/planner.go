// Package planner computes sort plans as a pure function of library state.
// The algorithm and its guarantees are described in docs/SORTING.md.
package planner

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/adelvecchio/spotify-playlist-sorter/internal/domain"
)

const likedSongsName = "Liked Songs"

// Input is the library state a plan is computed from.
type Input struct {
	UserID      string
	LikedTracks []domain.Track
	// Playlists are all of the user's playlists; those in scope must have TracksLoaded.
	Playlists []domain.Playlist
	// Tracks holds every known track by ID, with PrimaryGenre resolved.
	Tracks map[string]domain.Track
}

type target struct {
	key          string
	playlistID   string // empty when created by the plan
	playlistName string
	adopted      bool
	kept         bool // a kept playlist filled with this bucket
}

// Build computes the plan that leaves every pool track in exactly one playlist.
func Build(in Input, opts domain.PlanOptions) *domain.SortPlan {
	plan := &domain.SortPlan{
		ID:                   uuid.New().String(),
		CreatedAt:            time.Now(),
		Options:              opts,
		TotalLikedTracks:     len(in.LikedTracks),
		TracksToAdd:          []domain.TrackMove{},
		TracksToRemove:       []domain.TrackMove{},
		DuplicatesToCollapse: []domain.TrackMove{},
		PlaylistsToCreate:    []string{},
		PlaylistsToAdopt:     []domain.PlaylistAdoption{},
		PlaylistsToDelete:    []domain.PlaylistRef{},
		PlaylistsToUpdate:    []domain.PlaylistUpdate{},
		UncategorizedTracks:  []domain.Track{},
		GenreStats:           []domain.GenreStat{},
		Assessments:          []domain.PlaylistAssessment{},
		EnabledGroups:        opts.EnabledGroups,
	}

	rules := keepRules(in, opts)
	scope := scopePlaylists(in, rules, opts)
	keptHome := keptTracks(in, rules)
	fills, pinned := fillTargets(rules)
	liked := make(map[string]bool, len(in.LikedTracks))
	for _, t := range in.LikedTracks {
		liked[t.ID] = true
	}

	pool := buildPool(in, scope, keptHome, opts.IncludeLikedSongs)
	plan.TotalPoolTracks = len(pool)
	for _, t := range pool {
		if t.PrimaryGenre == "" {
			plan.UncategorizedTracks = append(plan.UncategorizedTracks, t)
		} else if t.GenreSource != "" {
			plan.InferredGenreTracks++
		}
	}

	buckets := assignBuckets(pool, opts, pinned)
	excluded := excludedKeys(opts.ExcludedBuckets)
	targets := chooseTargets(buckets, scope, excluded, fills)

	// Current state of scope playlists: track multiplicity and which playlists hold each track.
	counts := make(map[string]map[string]int, len(scope))
	holders := make(map[string][]*domain.Playlist)
	for _, p := range scope {
		c := map[string]int{}
		for _, id := range p.TrackIDs {
			if c[id] == 0 {
				holders[id] = append(holders[id], p)
			}
			c[id]++
		}
		counts[p.ID] = c
	}

	// Desired state, keyed by playlist ID ("" + bucket key for playlists to create).
	desired := map[string]map[string]bool{}
	want := func(pid, trackID string) {
		if desired[pid] == nil {
			desired[pid] = map[string]bool{}
		}
		desired[pid][trackID] = true
	}
	targetPID := func(t *target) string {
		if t.playlistID != "" {
			return t.playlistID
		}
		return "new:" + t.key
	}

	inPool := make(map[string]bool, len(pool))
	for _, t := range pool {
		inPool[t.ID] = true
	}
	// Scope tracks outside the pool: those living in a kept playlist leave the scope playlist,
	// anything else (e.g. a track with no metadata) stays put so its playlist is never deleted.
	for _, p := range scope {
		seen := map[string]bool{}
		for _, id := range p.TrackIDs {
			if inPool[id] || seen[id] {
				continue
			}
			seen[id] = true
			if home, ok := keptHome[id]; ok {
				plan.TracksToRemove = append(plan.TracksToRemove, keptMove(in.Tracks[id], id, p, home))
				continue
			}
			want(p.ID, id)
		}
	}

	for _, t := range pool {
		key := buckets.trackKeys[t.ID]
		if excluded[key] {
			// Excluded buckets are left untouched: the track stays wherever it already is.
			for _, p := range holders[t.ID] {
				want(p.ID, t.ID)
			}
			continue
		}
		want(targetPID(targets[key]), t.ID)
	}

	for _, t := range pool {
		key := buckets.trackKeys[t.ID]
		if excluded[key] {
			continue
		}
		tg := targets[key]
		pid := targetPID(tg)
		track := t

		if counts[pid][t.ID] == 0 {
			from, fromName := "", ""
			if hs := holders[t.ID]; len(hs) > 0 {
				from, fromName = hs[0].ID, hs[0].Name
			} else if liked[t.ID] {
				fromName = likedSongsName
			}
			plan.TracksToAdd = append(plan.TracksToAdd, move(track, buckets, tg, from, fromName,
				addReason(track, buckets.byKey[key])))
		} else if counts[pid][t.ID] > 1 {
			plan.DuplicatesToCollapse = append(plan.DuplicatesToCollapse, move(track, buckets, tg, pid, tg.playlistName,
				fmt.Sprintf("Appears %d times in %s; keep one copy", counts[pid][t.ID], tg.playlistName)))
		}

		for _, p := range holders[t.ID] {
			if p.ID == pid {
				continue
			}
			reason := fmt.Sprintf("Belongs to %s", tg.playlistName)
			if counts[pid][t.ID] > 0 {
				reason = fmt.Sprintf("Duplicate: already in %s", tg.playlistName)
			}
			plan.TracksToRemove = append(plan.TracksToRemove, move(track, buckets, tg, p.ID, p.Name, reason))
		}
	}

	targetIDs := map[string]bool{}
	for _, key := range buckets.sortedKeys() {
		bk := buckets.byKey[key]
		stat := domain.GenreStat{
			Genre:        bk.name,
			TrackCount:   len(bk.tracks),
			Excluded:     excluded[key],
			MergedGenres: sortedSet(bk.sources),
		}
		if tg, ok := targets[key]; ok {
			stat.PlaylistID = tg.playlistID
			stat.PlaylistName = tg.playlistName
			stat.IsNew = tg.playlistID == ""
			if tg.playlistID == "" {
				plan.PlaylistsToCreate = append(plan.PlaylistsToCreate, bk.name)
			} else {
				targetIDs[tg.playlistID] = true
			}
		}
		plan.GenreStats = append(plan.GenreStats, stat)
	}

	for _, p := range scope {
		if tg := adoptedTarget(targets, p.ID); tg != nil {
			plan.PlaylistsToAdopt = append(plan.PlaylistsToAdopt, domain.PlaylistAdoption{
				PlaylistID:   p.ID,
				PlaylistName: p.Name,
				Description:  domain.ManagedDescription(p.Description, buckets.byKey[tg.key].name),
				Bucket:       buckets.byKey[tg.key].name,
			})
		}
		if targetIDs[p.ID] || len(desired[p.ID]) > 0 || p.UnmovableItems > 0 {
			continue
		}
		reason := "Its tracks were redistributed to genre playlists"
		if p.ManagedByApp {
			reason = "Managed playlist no longer needed"
		}
		plan.PlaylistsToDelete = append(plan.PlaylistsToDelete, domain.PlaylistRef{ID: p.ID, Name: p.Name, Reason: reason})
	}

	for _, r := range rules {
		if r.owned && r.rule.Clean {
			plan.DuplicatesToCollapse = append(plan.DuplicatesToCollapse, keptDuplicates(in, r.playlist)...)
		}
		if r.owned && (r.rule.Name != "" || r.rule.Description != "") {
			plan.PlaylistsToUpdate = append(plan.PlaylistsToUpdate, keptUpdate(r))
		}
	}

	plan.Assessments = assessPlaylists(scope, in.Tracks, liked, buckets, targets)
	return plan
}

// keptPlaylist is a kept playlist with its rule; owned is false for followed playlists,
// which are never modified whatever the rule says.
type keptPlaylist struct {
	playlist *domain.Playlist
	rule     domain.KeepRule
	owned    bool
}

// keepRules resolves KeepPlaylistIDs and KeepRules (a rule wins) to kept playlists, ordered by ID.
func keepRules(in Input, opts domain.PlanOptions) []keptPlaylist {
	byID := map[string]domain.KeepRule{}
	for _, id := range opts.KeepPlaylistIDs {
		byID[id] = domain.KeepRule{PlaylistID: id}
	}
	for _, r := range opts.KeepRules {
		byID[r.PlaylistID] = r
	}
	var out []keptPlaylist
	for i := range in.Playlists {
		p := &in.Playlists[i]
		if r, ok := byID[p.ID]; ok {
			out = append(out, keptPlaylist{playlist: p, rule: r, owned: p.IsOwnedBy(in.UserID)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].playlist.ID < out[j].playlist.ID })
	return out
}

// fillTargets returns, per bucket key, the kept playlist that bucket fills and the pinned bucket
// names. When several kept playlists name the same genre, the lowest playlist ID wins.
func fillTargets(rules []keptPlaylist) (map[string]*keptPlaylist, map[string]string) {
	fills := map[string]*keptPlaylist{}
	pinned := map[string]string{}
	for i := range rules {
		r := &rules[i]
		g := strings.TrimSpace(r.rule.FillGenre)
		if g == "" || !r.owned || !r.playlist.TracksLoaded {
			continue
		}
		key := bucketKey(g)
		if _, taken := fills[key]; taken {
			continue
		}
		if key == fallbackKey {
			g = FallbackBucket
		}
		fills[key] = r
		pinned[key] = g
	}
	return fills, pinned
}

func (r keptPlaylist) displayName() string {
	if r.rule.Name != "" {
		return r.rule.Name
	}
	return r.playlist.Name
}

// keptDuplicates lists the tracks repeated inside a kept playlist, in playlist order.
func keptDuplicates(in Input, p *domain.Playlist) []domain.TrackMove {
	counts := map[string]int{}
	for _, id := range p.TrackIDs {
		counts[id]++
	}
	var out []domain.TrackMove
	for _, id := range p.TrackIDs {
		if counts[id] < 2 {
			continue
		}
		m := keptMove(in.Tracks[id], id, p, p)
		m.Reason = fmt.Sprintf("Appears %d times in %s; keep one copy", counts[id], p.Name)
		out = append(out, m)
		counts[id] = 0
	}
	return out
}

func keptUpdate(r keptPlaylist) domain.PlaylistUpdate {
	u := domain.PlaylistUpdate{PlaylistID: r.playlist.ID, PlaylistName: r.playlist.Name, Name: r.rule.Name}
	if r.rule.Description != "" {
		u.Description = r.rule.Description
		if r.playlist.ManagedByApp {
			// Keep the managed tags so the playlist is still recognised once it is no longer kept.
			u.Description = domain.ManagedDescription(r.rule.Description, r.playlist.AssignedGenre)
		} else {
			u.Description = domain.TruncateDescription(u.Description, domain.MaxDescriptionLength)
		}
	}
	return u
}

// scopePlaylists returns the owned playlists the plan may modify: managed ones and those selected
// for rework, or every owned playlist with ReworkAll. Kept playlists are never in scope.
func scopePlaylists(in Input, rules []keptPlaylist, opts domain.PlanOptions) []*domain.Playlist {
	rework := toSet(opts.ReworkPlaylistIDs)
	keep := map[string]bool{}
	for _, r := range rules {
		keep[r.playlist.ID] = true
	}
	var scope []*domain.Playlist
	for i := range in.Playlists {
		p := &in.Playlists[i]
		if !p.IsOwnedBy(in.UserID) || !p.TracksLoaded || keep[p.ID] {
			continue
		}
		if opts.ReworkAll || p.ManagedByApp || rework[p.ID] {
			scope = append(scope, p)
		}
	}
	return scope
}

// keptTracks maps each track of a kept playlist to the first kept playlist holding it.
func keptTracks(in Input, rules []keptPlaylist) map[string]*domain.Playlist {
	home := map[string]*domain.Playlist{}
	for _, r := range rules {
		p := r.playlist
		for _, id := range p.TrackIDs {
			if _, ok := home[id]; !ok {
				home[id] = p
			}
		}
	}
	return home
}

func keptMove(t domain.Track, id string, from, home *domain.Playlist) domain.TrackMove {
	return domain.TrackMove{
		TrackID:          id,
		TrackName:        t.Name,
		ArtistName:       t.FirstArtistName(),
		AlbumImage:       t.AlbumImage,
		Genre:            t.PrimaryGenre,
		FromPlaylist:     from.ID,
		FromPlaylistName: from.Name,
		ToPlaylist:       home.ID,
		ToPlaylistName:   home.Name,
		Reason:           fmt.Sprintf("Already in kept playlist %s", home.Name),
	}
}

func toSet(ids []string) map[string]bool {
	m := make(map[string]bool, len(ids))
	for _, id := range ids {
		m[id] = true
	}
	return m
}

// buildPool collects the distinct tracks to sort; tracks already in a kept playlist are left out.
func buildPool(in Input, scope []*domain.Playlist, kept map[string]*domain.Playlist, includeLiked bool) []domain.Track {
	seen := map[string]bool{}
	var pool []domain.Track
	add := func(id string) {
		if id == "" || seen[id] || kept[id] != nil {
			return
		}
		t, ok := in.Tracks[id]
		if !ok {
			return
		}
		seen[id] = true
		pool = append(pool, t)
	}
	if includeLiked {
		for _, t := range in.LikedTracks {
			add(t.ID)
		}
	}
	for _, p := range scope {
		for _, id := range p.TrackIDs {
			add(id)
		}
	}
	return pool
}

// chooseTargets picks the playlist each non-excluded bucket fills: an existing managed
// playlist for that genre, else an adopted rework playlist, else a new playlist.
func chooseTargets(b *bucketing, scope []*domain.Playlist, excluded map[string]bool, fills map[string]*keptPlaylist) map[string]*target {
	targets := map[string]*target{}
	for key, r := range fills {
		if _, ok := b.byKey[key]; ok && !excluded[key] {
			targets[key] = &target{key: key, playlistID: r.playlist.ID, playlistName: r.displayName(), kept: true}
		}
	}

	managed := map[string]*domain.Playlist{}
	for _, p := range scope {
		if !p.ManagedByApp {
			continue
		}
		name := p.AssignedGenre
		if name == "" {
			name = p.Name
		}
		key := bucketKey(name)
		if cur, ok := managed[key]; !ok || len(p.TrackIDs) > len(cur.TrackIDs) ||
			(len(p.TrackIDs) == len(cur.TrackIDs) && p.ID < cur.ID) {
			managed[key] = p
		}
	}
	for key := range b.byKey {
		if excluded[key] {
			continue
		}
		if p, ok := managed[key]; ok && targets[key] == nil {
			targets[key] = &target{key: key, playlistID: p.ID, playlistName: p.Name}
		}
	}

	type candidate struct {
		key       string
		p         *domain.Playlist
		overlap   int
		nameMatch bool
	}
	var cands []candidate
	for _, p := range scope {
		if p.ManagedByApp {
			continue
		}
		distinct := map[string]bool{}
		perBucket := map[string]int{}
		for _, id := range p.TrackIDs {
			if distinct[id] {
				continue
			}
			distinct[id] = true
			if key, ok := b.trackKeys[id]; ok {
				perBucket[key]++
			}
		}
		for key, n := range perBucket {
			if excluded[key] || targets[key] != nil {
				continue
			}
			nameMatch := bucketKey(p.Name) == key
			// Adopt only a playlist that is already mostly this genre, so its name stays meaningful.
			if nameMatch || n*2 > len(distinct) {
				cands = append(cands, candidate{key: key, p: p, overlap: n, nameMatch: nameMatch})
			}
		}
	}
	sort.Slice(cands, func(i, j int) bool {
		a, c := cands[i], cands[j]
		if a.nameMatch != c.nameMatch {
			return a.nameMatch
		}
		if a.overlap != c.overlap {
			return a.overlap > c.overlap
		}
		if a.p.ID != c.p.ID {
			return a.p.ID < c.p.ID
		}
		return a.key < c.key
	})
	used := map[string]bool{}
	for _, c := range cands {
		if targets[c.key] != nil || used[c.p.ID] {
			continue
		}
		used[c.p.ID] = true
		targets[c.key] = &target{key: c.key, playlistID: c.p.ID, playlistName: c.p.Name, adopted: true}
	}

	for key, bk := range b.byKey {
		if excluded[key] || targets[key] != nil {
			continue
		}
		targets[key] = &target{key: key, playlistName: bk.name}
	}
	return targets
}

func adoptedTarget(targets map[string]*target, playlistID string) *target {
	for _, t := range targets {
		if t.adopted && t.playlistID == playlistID {
			return t
		}
	}
	return nil
}

func move(t domain.Track, b *bucketing, tg *target, from, fromName, reason string) domain.TrackMove {
	return domain.TrackMove{
		TrackID:          t.ID,
		TrackName:        t.Name,
		ArtistName:       t.FirstArtistName(),
		AlbumImage:       t.AlbumImage,
		Genre:            t.PrimaryGenre,
		Bucket:           b.byKey[tg.key].name,
		FromPlaylist:     from,
		FromPlaylistName: fromName,
		ToPlaylist:       tg.playlistID,
		ToPlaylistName:   tg.playlistName,
		Reason:           reason,
	}
}

func addReason(t domain.Track, bk *bucket) string {
	var reason string
	switch {
	case t.PrimaryGenre == "":
		return "No genre found for this track's artists, even from similar artists"
	case bucketKey(t.PrimaryGenre) != bk.key:
		reason = fmt.Sprintf("Genre '%s' grouped into '%s'", t.PrimaryGenre, bk.name)
	default:
		reason = "Song belongs to this genre"
	}
	if t.GenreSource != "" {
		reason += fmt.Sprintf(" (genre inferred from %s)", t.GenreSource)
	}
	return reason
}

func sortedSet(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
