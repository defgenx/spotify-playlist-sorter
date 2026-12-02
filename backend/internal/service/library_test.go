package service

import (
	"testing"

	"github.com/adelvecchio/spotify-playlist-sorter/internal/domain"
)

func TestInferFromPlaylists(t *testing.T) {
	snap := &Snapshot{tracks: map[string]domain.Track{}}
	ids := []string{}
	for _, g := range []string{"indie rock", "garage rock", "hard rock", "punk rock", "pop"} {
		id := "t-" + g
		snap.tracks[id] = domain.Track{ID: id, PrimaryGenre: g}
		ids = append(ids, id)
	}
	snap.tracks["unknown"] = domain.Track{ID: "unknown"}
	snap.tracks["elsewhere"] = domain.Track{ID: "elsewhere"}
	snap.playlists = []domain.Playlist{
		{ID: "p1", TracksLoaded: true, TrackIDs: append(ids, "unknown")},
		{ID: "p2", TracksLoaded: false, TrackIDs: []string{"elsewhere"}},
	}

	inferFromPlaylists(snap)

	if got := snap.tracks["unknown"]; got.PrimaryGenre != "Rock" || got.GenreSource == "" {
		t.Fatalf("unknown = %+v, want Rock inferred from playlists", got)
	}
	if got := snap.tracks["elsewhere"]; got.PrimaryGenre != "" {
		t.Fatalf("tracks of unloaded playlists must stay unknown: %+v", got)
	}
}
