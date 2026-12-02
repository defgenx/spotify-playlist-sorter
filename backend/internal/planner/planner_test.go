package planner

import (
	"fmt"
	"testing"

	"github.com/adelvecchio/spotify-playlist-sorter/internal/domain"
)

const user = "me"

type lib struct {
	in Input
}

func newLib() *lib {
	return &lib{in: Input{UserID: user, Tracks: map[string]domain.Track{}}}
}

func (l *lib) track(id, g string, liked bool) {
	t := domain.Track{ID: id, Name: "song " + id, PrimaryGenre: g, Liked: liked}
	l.in.Tracks[id] = t
	if liked {
		l.in.LikedTracks = append(l.in.LikedTracks, t)
	}
}

func (l *lib) playlist(id, name string, managed bool, ids ...string) *domain.Playlist {
	p := domain.Playlist{ID: id, Name: name, OwnerID: user, ManagedByApp: managed, TrackIDs: ids, TracksLoaded: true}
	if managed {
		p.AssignedGenre = name
	}
	l.in.Playlists = append(l.in.Playlists, p)
	return &l.in.Playlists[len(l.in.Playlists)-1]
}

// apply simulates executing the plan and returns final playlist contents by playlist name.
func apply(t *testing.T, l *lib, plan *domain.SortPlan) map[string][]string {
	t.Helper()
	contents := map[string][]string{}
	names := map[string]string{}
	for _, p := range l.in.Playlists {
		if p.IsOwnedBy(user) {
			contents[p.ID] = append([]string(nil), p.TrackIDs...)
			names[p.ID] = p.Name
		}
	}
	for _, b := range plan.PlaylistsToCreate {
		contents["new:"+b] = nil
		names["new:"+b] = b
	}
	pid := func(m domain.TrackMove) string {
		if m.ToPlaylist != "" {
			return m.ToPlaylist
		}
		return "new:" + m.Bucket
	}
	for _, m := range plan.TracksToAdd {
		contents[pid(m)] = append(contents[pid(m)], m.TrackID)
	}
	removeAll := func(p, id string) {
		var kept []string
		for _, x := range contents[p] {
			if x != id {
				kept = append(kept, x)
			}
		}
		contents[p] = kept
	}
	for _, m := range plan.TracksToRemove {
		removeAll(m.FromPlaylist, m.TrackID)
	}
	for _, m := range plan.DuplicatesToCollapse {
		removeAll(pid(m), m.TrackID)
		contents[pid(m)] = append(contents[pid(m)], m.TrackID)
	}
	for _, d := range plan.PlaylistsToDelete {
		if len(contents[d.ID]) != 0 {
			t.Fatalf("plan deletes non-empty playlist %s: %v", d.Name, contents[d.ID])
		}
		delete(contents, d.ID)
	}
	byName := map[string][]string{}
	for id, c := range contents {
		byName[names[id]] = c
	}
	return byName
}

func assertNoDuplicates(t *testing.T, final map[string][]string) {
	t.Helper()
	where := map[string]string{}
	for name, ids := range final {
		for _, id := range ids {
			if prev, ok := where[id]; ok {
				t.Fatalf("track %s is in both %q and %q", id, prev, name)
			}
			where[id] = name
		}
	}
}

func TestBuild_EveryTrackEndsInExactlyOnePlaylist(t *testing.T) {
	l := newLib()
	l.track("a", "indie rock", true)
	l.track("b", "indie rock", true)
	l.track("c", "techno", true)
	l.track("d", "", true)
	// "a" is misplaced in techno and duplicated twice inside indie rock.
	l.playlist("p-rock", "indie rock", true, "a", "a")
	l.playlist("p-techno", "techno", true, "a", "c")

	plan := Build(l.in, domain.PlanOptions{IncludeLikedSongs: true})
	final := apply(t, l, plan)
	assertNoDuplicates(t, final)

	if got := final["indie rock"]; len(got) != 2 {
		t.Fatalf("indie rock = %v, want a and b", got)
	}
	if got := final[FallbackBucket]; len(got) != 1 || got[0] != "d" {
		t.Fatalf("Other = %v, want [d]", got)
	}
	if len(plan.DuplicatesToCollapse) != 1 {
		t.Fatalf("want one duplicate to collapse, got %d", len(plan.DuplicatesToCollapse))
	}
}

func TestBuild_MaxPlaylistsCapsTargets(t *testing.T) {
	l := newLib()
	genres := []string{"indie rock", "garage rock", "hard rock", "techno", "house", "jazz", "zouk"}
	for i, g := range genres {
		for j := 0; j <= i; j++ {
			l.track(fmt.Sprintf("%s-%d", g, j), g, true)
		}
	}

	for _, max := range []int{1, 2, 3, 5} {
		plan := Build(l.in, domain.PlanOptions{IncludeLikedSongs: true, MaxPlaylists: max})
		if n := len(plan.GenreStats); n > max {
			t.Fatalf("max=%d: got %d buckets: %+v", max, n, plan.GenreStats)
		}
		final := apply(t, l, plan)
		assertNoDuplicates(t, final)
		total := 0
		for _, ids := range final {
			total += len(ids)
		}
		if total != len(l.in.LikedTracks) {
			t.Fatalf("max=%d: %d tracks placed, want %d", max, total, len(l.in.LikedTracks))
		}
	}
}

func TestBuild_CapConsolidatesFamiliesBeforeOther(t *testing.T) {
	l := newLib()
	for i := 0; i < 3; i++ {
		l.track(fmt.Sprintf("r%d", i), "garage rock", true)
		l.track(fmt.Sprintf("s%d", i), "stoner rock", true)
	}
	for i := 0; i < 10; i++ {
		l.track(fmt.Sprintf("t%d", i), "techno", true)
	}
	plan := Build(l.in, domain.PlanOptions{IncludeLikedSongs: true, MaxPlaylists: 2})
	final := apply(t, l, plan)
	if len(final["Rock"]) != 6 || len(final["techno"]) != 10 {
		t.Fatalf("want Rock(6) + techno(10), got %v", plan.GenreStats)
	}
}

func TestBuild_MinTracksFoldsSmallGenres(t *testing.T) {
	l := newLib()
	l.track("a", "garage rock", true)
	for i := 0; i < 5; i++ {
		l.track(fmt.Sprintf("j%d", i), "jazz", true)
	}
	plan := Build(l.in, domain.PlanOptions{IncludeLikedSongs: true, MinTracksPerPlaylist: 3})
	final := apply(t, l, plan)
	if len(final["Other"]) != 1 || len(final["jazz"]) != 5 {
		t.Fatalf("got %v", final)
	}
}

func TestBuild_ReworkAdoptsMatchingPlaylistAndDeletesTheRest(t *testing.T) {
	l := newLib()
	l.track("a", "techno", false)
	l.track("b", "techno", false)
	l.track("c", "jazz", true)
	l.track("d", "jazz", false)
	l.playlist("p-club", "Club nights", false, "a", "b", "c")
	l.playlist("p-mix", "Random mix", false, "d", "a")
	l.playlist("p-keep", "Untouched", false, "a")

	plan := Build(l.in, domain.PlanOptions{
		IncludeLikedSongs: true,
		ReworkPlaylistIDs: []string{"p-club", "p-mix"},
	})
	final := apply(t, l, plan)

	if len(plan.PlaylistsToAdopt) != 1 || plan.PlaylistsToAdopt[0].PlaylistID != "p-club" {
		t.Fatalf("want p-club adopted for techno, got %+v", plan.PlaylistsToAdopt)
	}
	if got := final["Club nights"]; len(got) != 2 {
		t.Fatalf("Club nights = %v, want techno tracks only", got)
	}
	if got := final["jazz"]; len(got) != 2 {
		t.Fatalf("jazz = %v, want c and d", got)
	}
	if _, ok := final["Random mix"]; ok {
		t.Fatalf("Random mix should have been deleted, plan: %+v", plan.PlaylistsToDelete)
	}
	if got := final["Untouched"]; len(got) != 1 {
		t.Fatalf("playlists outside the rework must not change, got %v", got)
	}
}

func TestBuild_UnmovableItemsPreventDeletion(t *testing.T) {
	l := newLib()
	l.track("a", "jazz", true)
	p := l.playlist("p-mix", "Mix", false, "a")
	p.UnmovableItems = 2
	l.track("b", "techno", true)

	plan := Build(l.in, domain.PlanOptions{IncludeLikedSongs: true, ReworkPlaylistIDs: []string{"p-mix"}})
	for _, d := range plan.PlaylistsToDelete {
		if d.ID == "p-mix" {
			t.Fatal("a playlist holding local files or episodes must not be deleted")
		}
	}
}

func TestBuild_ExcludedBucketIsLeftAlone(t *testing.T) {
	l := newLib()
	l.track("a", "jazz", true)
	l.track("b", "techno", true)
	l.playlist("p-old", "techno", true, "a")

	plan := Build(l.in, domain.PlanOptions{
		IncludeLikedSongs: true,
		ExcludedBuckets:   map[string]bool{"jazz": true},
	})
	for _, m := range append(plan.TracksToAdd, plan.TracksToRemove...) {
		if m.TrackID == "a" {
			t.Fatalf("excluded track was moved: %+v", m)
		}
	}
	for _, name := range plan.PlaylistsToCreate {
		if name == "jazz" {
			t.Fatal("excluded bucket must not be created")
		}
	}
}

func TestBuild_GroupingMergesManagedPlaylists(t *testing.T) {
	l := newLib()
	l.track("a", "indie rock", true)
	l.track("b", "garage rock", true)
	l.playlist("p-indie", "indie rock", true, "a")
	l.playlist("p-garage", "garage rock", true, "b")
	l.playlist("p-rock", "Rock", true)

	plan := Build(l.in, domain.PlanOptions{IncludeLikedSongs: true, EnabledGroups: map[string]bool{"Rock": true}})
	final := apply(t, l, plan)
	if len(final["Rock"]) != 2 || len(plan.PlaylistsToDelete) != 2 {
		t.Fatalf("want both tracks in Rock and two playlists deleted, got %v / %+v", final, plan.PlaylistsToDelete)
	}
}

func TestBuild_Deterministic(t *testing.T) {
	l := newLib()
	for i := 0; i < 40; i++ {
		l.track(fmt.Sprintf("t%d", i), []string{"house", "techno", "jazz", "garage rock", "zouk"}[i%5], true)
	}
	first := Build(l.in, domain.PlanOptions{IncludeLikedSongs: true, MaxPlaylists: 3})
	for i := 0; i < 20; i++ {
		again := Build(l.in, domain.PlanOptions{IncludeLikedSongs: true, MaxPlaylists: 3})
		if fmt.Sprint(again.GenreStats) != fmt.Sprint(first.GenreStats) {
			t.Fatalf("non-deterministic buckets:\n%v\n%v", first.GenreStats, again.GenreStats)
		}
	}
}

func TestBuild_ReworkAllKeepsOnlyChosenPlaylists(t *testing.T) {
	l := newLib()
	l.track("a", "techno", true)
	l.track("b", "techno", false)
	l.track("c", "jazz", true)
	l.track("k", "jazz", true)
	l.playlist("p-mix", "Summer mix", false, "a", "c")
	l.playlist("p-old", "Old stuff", false, "b", "k")
	l.playlist("p-fav", "Favourites", false, "k", "c")
	followed := domain.Playlist{ID: "p-ext", Name: "Editorial", OwnerID: "someone", TrackIDs: []string{"a"}, TracksLoaded: true}
	l.in.Playlists = append(l.in.Playlists, followed)

	plan := Build(l.in, domain.PlanOptions{IncludeLikedSongs: true, ReworkAll: true, KeepPlaylistIDs: []string{"p-fav"}})
	final := apply(t, l, plan)
	assertNoDuplicates(t, final)

	if got := final["Favourites"]; len(got) != 2 {
		t.Fatalf("kept playlist changed: %v", got)
	}
	if _, ok := final["Summer mix"]; ok {
		t.Fatalf("Summer mix should be deleted, final = %v", final)
	}
	if _, ok := final["Old stuff"]; ok {
		t.Fatalf("Old stuff should be deleted, final = %v", final)
	}
	if got := final["techno"]; len(got) != 2 {
		t.Fatalf("techno = %v, want a and b", got)
	}
	if _, ok := final["jazz"]; ok {
		t.Fatalf("jazz tracks all live in the kept playlist; no jazz playlist expected: %v", final)
	}
	for _, d := range plan.PlaylistsToDelete {
		if d.ID == "p-ext" || d.ID == "p-fav" {
			t.Fatalf("plan deletes %s", d.Name)
		}
	}
	for _, m := range append(plan.TracksToRemove, plan.TracksToAdd...) {
		if m.FromPlaylist == "p-ext" || m.FromPlaylist == "p-fav" || m.ToPlaylist == "p-ext" {
			t.Fatalf("plan touches a kept or followed playlist: %+v", m)
		}
	}
}

func TestBuild_KeptPlaylistOverridesManaged(t *testing.T) {
	l := newLib()
	l.track("a", "techno", true)
	l.playlist("p-techno", "techno", true, "a")

	plan := Build(l.in, domain.PlanOptions{IncludeLikedSongs: true, KeepPlaylistIDs: []string{"p-techno"}})
	if len(plan.TracksToAdd)+len(plan.TracksToRemove)+len(plan.PlaylistsToDelete)+len(plan.PlaylistsToCreate) != 0 {
		t.Fatalf("kept managed playlist should make the plan a no-op: %+v", plan)
	}
}

func TestBuild_KeepAndFillAddsGenreWithoutRemoving(t *testing.T) {
	l := newLib()
	l.track("r1", "indie rock", true)
	l.track("r2", "garage rock", true)
	l.track("j1", "jazz", true)
	l.track("x", "techno", false)
	// The kept playlist holds a techno track that does not match its fill genre.
	l.playlist("p-mine", "My Rock", false, "x")
	l.playlist("p-rock", "Rock", true, "r1")

	plan := Build(l.in, domain.PlanOptions{
		IncludeLikedSongs: true,
		KeepRules:         []domain.KeepRule{{PlaylistID: "p-mine", FillGenre: "Rock"}},
	})
	final := apply(t, l, plan)
	assertNoDuplicates(t, final)

	got := map[string]bool{}
	for _, id := range final["My Rock"] {
		got[id] = true
	}
	if !got["x"] || !got["r1"] || !got["r2"] || got["j1"] || len(got) != 3 {
		t.Fatalf("My Rock = %v, want x kept plus r1 and r2", final["My Rock"])
	}
	if _, ok := final["Rock"]; ok {
		t.Fatalf("managed Rock playlist should be emptied into the kept one: %v", final)
	}
	for _, m := range plan.TracksToRemove {
		if m.FromPlaylist == "p-mine" {
			t.Fatalf("plan removes %s from the kept playlist", m.TrackID)
		}
	}
}

func TestBuild_FillGenreIsNeverFoldedAway(t *testing.T) {
	l := newLib()
	l.track("z", "zouk", true)
	for i := 0; i < 5; i++ {
		l.track(fmt.Sprintf("t%d", i), "techno", true)
	}
	l.playlist("p-zouk", "Zouk night", false)

	plan := Build(l.in, domain.PlanOptions{
		IncludeLikedSongs:    true,
		MinTracksPerPlaylist: 3,
		KeepRules:            []domain.KeepRule{{PlaylistID: "p-zouk", FillGenre: "zouk"}},
	})
	final := apply(t, l, plan)
	if got := final["Zouk night"]; len(got) != 1 || got[0] != "z" {
		t.Fatalf("Zouk night = %v, want [z]", got)
	}
}

func TestBuild_KeepCleanCollapsesRepeatsOnly(t *testing.T) {
	l := newLib()
	l.track("a", "jazz", true)
	l.track("b", "techno", true)
	l.playlist("p-keep", "Mix", false, "a", "b", "a", "a")

	plan := Build(l.in, domain.PlanOptions{
		IncludeLikedSongs: true,
		KeepRules:         []domain.KeepRule{{PlaylistID: "p-keep", Clean: true}},
	})
	final := apply(t, l, plan)
	if got := final["Mix"]; len(got) != 2 {
		t.Fatalf("Mix = %v, want a and b once each", got)
	}
	if len(plan.TracksToAdd) != 0 || len(plan.PlaylistsToCreate) != 0 {
		t.Fatalf("songs of a kept playlist must not be sorted elsewhere: %+v", plan.TracksToAdd)
	}
}

func TestBuild_KeepRenameAndFollowedRulesIgnored(t *testing.T) {
	l := newLib()
	l.track("a", "jazz", true)
	l.playlist("p-keep", "Old name", false, "a")
	l.in.Playlists = append(l.in.Playlists, domain.Playlist{ID: "p-ext", Name: "Editorial", OwnerID: "someone", TracksLoaded: true})

	plan := Build(l.in, domain.PlanOptions{
		IncludeLikedSongs: true,
		KeepRules: []domain.KeepRule{
			{PlaylistID: "p-keep", Name: "New name", Description: "mine"},
			{PlaylistID: "p-ext", Name: "Hijack", Clean: true},
		},
	})
	if len(plan.PlaylistsToUpdate) != 1 {
		t.Fatalf("want one update, got %+v", plan.PlaylistsToUpdate)
	}
	u := plan.PlaylistsToUpdate[0]
	if u.PlaylistID != "p-keep" || u.Name != "New name" || u.Description != "mine" {
		t.Fatalf("unexpected update %+v", u)
	}
}

func TestBuild_FamiliesOnlyCreatesMainCategories(t *testing.T) {
	l := newLib()
	l.track("a", "indie rock", true)
	l.track("b", "garage rock", true)
	l.track("c", "deep house", true)
	l.track("d", "chanson", true)
	l.playlist("p-indie", "indie rock", true, "a")

	plan := Build(l.in, domain.PlanOptions{IncludeLikedSongs: true, FamiliesOnly: true})
	final := apply(t, l, plan)
	assertNoDuplicates(t, final)

	if len(final["Rock"]) != 2 || len(final["Electronic"]) != 1 || len(final[FallbackBucket]) != 1 {
		t.Fatalf("final = %v, want Rock(2), Electronic(1), Other(1)", final)
	}
	if _, ok := final["indie rock"]; ok {
		t.Fatalf("sub-genre playlist should be emptied and deleted: %v", final)
	}
}
