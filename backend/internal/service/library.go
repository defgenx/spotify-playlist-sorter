package service

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/zmb3/spotify/v2"

	"github.com/adelvecchio/spotify-playlist-sorter/internal/domain"
	"github.com/adelvecchio/spotify-playlist-sorter/internal/enrich"
	"github.com/adelvecchio/spotify-playlist-sorter/internal/genre"
	"github.com/adelvecchio/spotify-playlist-sorter/internal/planner"
	spotifyClient "github.com/adelvecchio/spotify-playlist-sorter/internal/spotify"
	"github.com/adelvecchio/spotify-playlist-sorter/internal/sse"
)

// snapshotTTL bounds how stale a cached library may be before it is re-fetched.
const snapshotTTL = 10 * time.Minute

// LibraryService fetches the user's library and caches it between requests.
type LibraryService struct {
	spotifyClient *spotifyClient.Client
	broadcaster   *sse.Broadcaster

	mu        sync.Mutex
	snapshots map[string]*Snapshot

	// Artist genres are global facts, shared across users for the process lifetime.
	artistMu     sync.RWMutex
	artistGenres map[string][]string
	artistSource map[string]string // inference source; absent when Spotify provided the genres
	inferTried   map[string]bool   // genre-less artists already run through the enricher

	enricher *enrich.Enricher // nil disables inference
}

// Snapshot is one user's library as last fetched from Spotify.
type Snapshot struct {
	mu          sync.Mutex
	userID      string
	fetchedAt   time.Time
	likedTracks []domain.Track
	playlists   []domain.Playlist
	tracks      map[string]domain.Track
}

// LibraryAnalysis summarises the user's liked songs.
type LibraryAnalysis struct {
	Playlists           []domain.Playlist            `json:"playlists"`
	GenreDistribution   map[string]int               `json:"genreDistribution"`
	TotalLikedSongs     int                          `json:"totalLikedSongs"`
	TracksWithGenre     int                          `json:"tracksWithGenre"`
	TracksWithoutGenre  int                          `json:"tracksWithoutGenre"`
	GroupingSuggestions []genre.GroupSuggestion      `json:"groupingSuggestions"`
	GenreGroups         map[string]*genre.GenreGroup `json:"genreGroups"`
	FetchedAt           time.Time                    `json:"fetchedAt"`
}

func NewLibraryService(client *spotifyClient.Client, broadcaster *sse.Broadcaster, enricher *enrich.Enricher) *LibraryService {
	return &LibraryService{
		spotifyClient: client,
		broadcaster:   broadcaster,
		snapshots:     map[string]*Snapshot{},
		artistGenres:  map[string][]string{},
		artistSource:  map[string]string{},
		inferTried:    map[string]bool{},
		enricher:      enricher,
	}
}

// Snapshot returns the cached library, fetching it when missing, stale, or refresh is set.
// Managed playlists are always loaded with their tracks.
func (s *LibraryService) Snapshot(ctx context.Context, client *spotify.Client, userID string, refresh bool) (*Snapshot, error) {
	s.mu.Lock()
	snap, ok := s.snapshots[userID]
	s.mu.Unlock()
	if ok && !refresh && time.Since(snap.fetchedAt) < snapshotTTL {
		return snap, nil
	}

	snap, err := s.fetchSnapshot(ctx, client, userID)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.snapshots[userID] = snap
	s.mu.Unlock()
	return snap, nil
}

// Invalidate drops the cached library, e.g. after the playlists were modified.
func (s *LibraryService) Invalidate(userID string) {
	s.mu.Lock()
	delete(s.snapshots, userID)
	s.mu.Unlock()
}

func (s *LibraryService) fetchSnapshot(ctx context.Context, client *spotify.Client, userID string) (*Snapshot, error) {
	log.Info().Str("userID", userID).Msg("Fetching library")

	s.broadcaster.SendProgress(userID, sse.PhaseFetchingLikedSongs, 0, 0, "Fetching your liked songs...")
	liked, err := s.spotifyClient.FetchAllLikedSongs(ctx, client, func(current, total int) {
		s.broadcaster.SendProgress(userID, sse.PhaseFetchingLikedSongs, current, total,
			fmt.Sprintf("Fetching liked songs: %d/%d", current, total))
	})
	if err != nil {
		return nil, fmt.Errorf("failed to fetch liked songs: %w", err)
	}

	s.broadcaster.SendProgress(userID, sse.PhaseFetchingPlaylists, 0, 0, "Fetching your playlists...")
	playlists, err := s.spotifyClient.FetchAllPlaylists(ctx, client, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch playlists: %w", err)
	}

	snap := &Snapshot{
		userID:      userID,
		fetchedAt:   time.Now(),
		likedTracks: liked,
		playlists:   playlists,
		tracks:      make(map[string]domain.Track, len(liked)),
	}
	for _, t := range liked {
		snap.tracks[t.ID] = t
	}

	var managed []string
	for _, p := range playlists {
		if p.ManagedByApp && p.IsOwnedBy(userID) {
			managed = append(managed, p.ID)
		}
	}

	snap.mu.Lock()
	defer snap.mu.Unlock()
	if err := s.loadPlaylistsLocked(ctx, client, snap, managed); err != nil {
		return nil, err
	}
	if err := s.resolveGenresLocked(ctx, client, snap); err != nil {
		return nil, err
	}

	log.Info().Int("liked", len(liked)).Int("playlists", len(playlists)).Msg("Library fetched")
	return snap, nil
}

// OwnedPlaylistIDs lists the IDs of every playlist the user owns.
func (s *Snapshot) OwnedPlaylistIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ids []string
	for _, p := range s.playlists {
		if p.IsOwnedBy(s.userID) {
			ids = append(ids, p.ID)
		}
	}
	return ids
}

// LoadPlaylists makes sure the given playlists' tracks and genres are loaded. A playlist that
// fails to load is skipped and reported in the returned error; the others are still loaded.
func (s *LibraryService) LoadPlaylists(ctx context.Context, client *spotify.Client, snap *Snapshot, ids []string) error {
	snap.mu.Lock()
	defer snap.mu.Unlock()
	loadErr := s.loadPlaylistsLocked(ctx, client, snap, ids)
	if err := s.resolveGenresLocked(ctx, client, snap); err != nil {
		return errors.Join(loadErr, err)
	}
	return loadErr
}

func (s *LibraryService) loadPlaylistsLocked(ctx context.Context, client *spotify.Client, snap *Snapshot, ids []string) error {
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	var pending []int
	for i := range snap.playlists {
		if want[snap.playlists[i].ID] && !snap.playlists[i].TracksLoaded {
			pending = append(pending, i)
		}
	}
	var errs []error
	for n, i := range pending {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(errs, err)...)
		}
		p := &snap.playlists[i]
		s.broadcaster.SendProgress(snap.userID, sse.PhaseFetchingPlaylists, n+1, len(pending),
			fmt.Sprintf("Loading playlist %s (%d/%d)", p.Name, n+1, len(pending)))
		items, err := s.spotifyClient.FetchPlaylistTracks(ctx, client, p.ID)
		if err != nil {
			errs = append(errs, fmt.Errorf("failed to load playlist %q: %w", p.Name, err))
			continue
		}
		p.TrackIDs = items.TrackIDs
		p.UnmovableItems = items.Unmovable
		p.TracksLoaded = true
		for _, t := range items.Tracks {
			if _, ok := snap.tracks[t.ID]; !ok {
				snap.tracks[t.ID] = t
			}
		}
	}
	return errors.Join(errs...)
}

// resolveGenresLocked fetches unknown artists and recomputes every track's primary genre.
func (s *LibraryService) resolveGenresLocked(ctx context.Context, client *spotify.Client, snap *Snapshot) error {
	var missing []spotify.ID
	seen := map[string]bool{}
	s.artistMu.RLock()
	for _, t := range snap.tracks {
		for _, a := range t.Artists {
			if a.ID == "" || seen[a.ID] {
				continue
			}
			seen[a.ID] = true
			if _, ok := s.artistGenres[a.ID]; !ok {
				missing = append(missing, spotify.ID(a.ID))
			}
		}
	}
	s.artistMu.RUnlock()

	if len(missing) > 0 {
		s.broadcaster.SendProgress(snap.userID, sse.PhaseFetchingArtists, 0, len(missing),
			fmt.Sprintf("Fetching genres for %d artists...", len(missing)))
		artists, err := s.spotifyClient.BatchFetchArtists(ctx, client, missing)
		if err != nil {
			return fmt.Errorf("failed to fetch artists: %w", err)
		}
		s.artistMu.Lock()
		for _, id := range missing {
			// Unknown artists are cached as genre-less so they are not re-requested.
			var genres []string
			if a := artists[id.String()]; a != nil {
				genres = a.Genres
			}
			s.artistGenres[id.String()] = genres
		}
		s.artistMu.Unlock()
	}

	s.inferGenresLocked(ctx, client, snap)

	s.artistMu.RLock()
	defer s.artistMu.RUnlock()
	apply := func(t *domain.Track) {
		// Copy artists: earlier PlannerInput clones share the old backing array.
		artists := append([]domain.Artist(nil), t.Artists...)
		lists := make([][]string, len(artists))
		for j := range artists {
			artists[j].Genres = s.artistGenres[artists[j].ID]
			lists[j] = artists[j].Genres
		}
		t.Artists = artists
		t.PrimaryGenre = genre.PrimaryGenre(lists)
		t.GenreSource = ""
		for _, a := range artists {
			if slices.Contains(a.Genres, t.PrimaryGenre) {
				t.GenreSource = s.artistSource[a.ID]
				break
			}
		}
	}
	for id, t := range snap.tracks {
		apply(&t)
		snap.tracks[id] = t
	}
	inferFromPlaylists(snap)
	for i := range snap.likedTracks {
		snap.likedTracks[i] = snap.tracks[snap.likedTracks[i].ID]
	}
	return nil
}

// PlannerInput copies the snapshot so a plan can be computed without holding its lock.
func (snap *Snapshot) PlannerInput() planner.Input {
	snap.mu.Lock()
	defer snap.mu.Unlock()
	return planner.Input{
		UserID:      snap.userID,
		LikedTracks: append([]domain.Track(nil), snap.likedTracks...),
		Playlists:   append([]domain.Playlist(nil), snap.playlists...),
		Tracks:      maps.Clone(snap.tracks),
	}
}

// Analysis summarises the genres of the user's liked songs.
func (snap *Snapshot) Analysis() *LibraryAnalysis {
	in := snap.PlannerInput()
	dist := map[string]int{}
	with := 0
	for _, t := range in.LikedTracks {
		if t.PrimaryGenre != "" {
			dist[t.PrimaryGenre]++
			with++
		}
	}
	return &LibraryAnalysis{
		Playlists:           in.Playlists,
		GenreDistribution:   dist,
		TotalLikedSongs:     len(in.LikedTracks),
		TracksWithGenre:     with,
		TracksWithoutGenre:  len(in.LikedTracks) - with,
		GroupingSuggestions: genre.SuggestGroupings(dist, 10),
		GenreGroups:         genre.GroupGenres(dist),
		FetchedAt:           snap.fetchedAt,
	}
}

// Assess describes the genre make-up of the given playlists, which must be loaded.
func (snap *Snapshot) Assess(ids []string) []domain.PlaylistAssessment {
	in := snap.PlannerInput()
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	var selected []*domain.Playlist
	for i := range in.Playlists {
		if want[in.Playlists[i].ID] && in.Playlists[i].TracksLoaded {
			selected = append(selected, &in.Playlists[i])
		}
	}
	liked := make(map[string]bool, len(in.LikedTracks))
	for _, t := range in.LikedTracks {
		liked[t.ID] = true
	}
	return planner.Assess(selected, in.Tracks, liked)
}

// inferGenresLocked runs the enricher on artists Spotify returned no genres for. Failures only
// leave those artists genre-less; they never fail the library load.
func (s *LibraryService) inferGenresLocked(ctx context.Context, client *spotify.Client, snap *Snapshot) {
	if s.enricher == nil {
		return
	}
	known := enrich.Known{ByName: map[string][]string{}, Vocabulary: map[string]bool{}}
	for _, g := range genre.KnownGenres() {
		known.Vocabulary[g] = true
	}
	targets := map[string]*enrich.Artist{}

	s.artistMu.RLock()
	for _, t := range snap.tracks {
		for _, a := range t.Artists {
			if a.ID == "" {
				continue
			}
			g := s.artistGenres[a.ID]
			if len(g) > 0 {
				if s.artistSource[a.ID] == "" {
					known.ByName[enrich.NameKey(a.Name)] = g
					for _, x := range g {
						known.Vocabulary[strings.ToLower(x)] = true
					}
				}
				continue
			}
			if s.inferTried[a.ID] {
				continue
			}
			target := targets[a.ID]
			if target == nil {
				target = &enrich.Artist{ID: a.ID, Name: a.Name}
				targets[a.ID] = target
			}
			for _, o := range t.Artists {
				if o.ID != a.ID && len(s.artistGenres[o.ID]) > 0 && s.artistSource[o.ID] == "" {
					target.Collaborators = append(target.Collaborators, s.artistGenres[o.ID])
				}
			}
		}
	}
	s.artistMu.RUnlock()
	if len(targets) == 0 {
		return
	}

	list := make([]enrich.Artist, 0, len(targets))
	for _, id := range slices.Sorted(maps.Keys(targets)) {
		list = append(list, *targets[id])
	}
	s.broadcaster.SendProgress(snap.userID, sse.PhaseFetchingArtists, 0, len(list),
		fmt.Sprintf("Finding genres for %d artists from similar artists...", len(list)))
	related := func(ctx context.Context, id string) ([]spotify.FullArtist, error) {
		return s.spotifyClient.RelatedArtists(ctx, client, id)
	}
	results := s.enricher.Infer(ctx, list, known, related, func(done, total int) {
		if done%10 == 0 || done == total {
			s.broadcaster.SendProgress(snap.userID, sse.PhaseFetchingArtists, done, total,
				fmt.Sprintf("Finding genres from similar artists: %d/%d", done, total))
		}
	})

	found := 0
	s.artistMu.Lock()
	for id, r := range results {
		s.inferTried[id] = true
		if len(r.Genres) > 0 {
			s.artistGenres[id] = r.Genres
			s.artistSource[id] = r.Source
			found++
		}
	}
	s.artistMu.Unlock()
	log.Info().Int("artists", len(list)).Int("resolved", len(results)).Int("found", found).Msg("Genre inference done")
}

// Playlist-based inference thresholds: a playlist votes only when enough of its tracks agree.
const (
	playlistMinGenred = 5
	playlistMinShare  = 0.5
)

// inferFromPlaylists gives each still genre-less track the dominant genre family of the loaded
// playlists that hold it; your own curation is the last signal left.
func inferFromPlaylists(snap *Snapshot) {
	dominant := map[string]string{}
	for _, p := range snap.playlists {
		if !p.TracksLoaded {
			continue
		}
		counts := map[string]int{}
		n := 0
		for _, id := range p.TrackIDs {
			if g := snap.tracks[id].PrimaryGenre; g != "" {
				counts[genre.GetParentGenre(g)]++
				n++
			}
		}
		if n < playlistMinGenred {
			continue
		}
		best := ""
		for _, f := range slices.Sorted(maps.Keys(counts)) {
			if counts[f] > counts[best] {
				best = f
			}
		}
		if float64(counts[best]) >= playlistMinShare*float64(n) {
			dominant[p.ID] = best
		}
	}

	votes := map[string]map[string]int{}
	for _, p := range snap.playlists {
		f, ok := dominant[p.ID]
		if !ok {
			continue
		}
		for _, id := range p.TrackIDs {
			if snap.tracks[id].PrimaryGenre != "" {
				continue
			}
			if votes[id] == nil {
				votes[id] = map[string]int{}
			}
			votes[id][f]++
		}
	}
	for id, v := range votes {
		best := ""
		for _, f := range slices.Sorted(maps.Keys(v)) {
			if v[f] > v[best] {
				best = f
			}
		}
		t := snap.tracks[id]
		t.PrimaryGenre = best
		t.GenreSource = "your playlists"
		snap.tracks[id] = t
	}
}
