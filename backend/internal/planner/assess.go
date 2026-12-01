package planner

import (
	"sort"

	"github.com/adelvecchio/spotify-playlist-sorter/internal/domain"
	"github.com/adelvecchio/spotify-playlist-sorter/internal/genre"
)

const topN = 5

// Assess describes the genre make-up of playlists, independently of any plan.
func Assess(playlists []*domain.Playlist, tracks map[string]domain.Track, liked map[string]bool) []domain.PlaylistAssessment {
	return assessPlaylists(playlists, tracks, liked, nil, nil)
}

func assessPlaylists(playlists []*domain.Playlist, tracks map[string]domain.Track, liked map[string]bool,
	b *bucketing, targets map[string]*target) []domain.PlaylistAssessment {

	occurrences := map[string]int{} // trackID -> number of assessed playlists containing it
	for _, p := range playlists {
		seen := map[string]bool{}
		for _, id := range p.TrackIDs {
			if !seen[id] {
				seen[id] = true
				occurrences[id]++
			}
		}
	}

	out := make([]domain.PlaylistAssessment, 0, len(playlists))
	for _, p := range playlists {
		a := domain.PlaylistAssessment{
			PlaylistID:     p.ID,
			Name:           p.Name,
			Managed:        p.ManagedByApp,
			AssignedGenre:  p.AssignedGenre,
			UnmovableItems: p.UnmovableItems,
			TopGenres:      []domain.GenreShare{},
			TopFamilies:    []domain.GenreShare{},
		}

		genres := map[string]int{}
		families := map[string]int{}
		seen := map[string]bool{}
		for _, id := range p.TrackIDs {
			if seen[id] {
				a.DuplicateItems++
				continue
			}
			seen[id] = true
			a.TrackCount++
			if liked[id] {
				a.LikedTracks++
			}
			if occurrences[id] > 1 {
				a.SharedTracks++
			}
			t, ok := tracks[id]
			if !ok || t.PrimaryGenre == "" {
				a.UnknownGenre++
				continue
			}
			genres[t.PrimaryGenre]++
			families[genre.GetParentGenre(t.PrimaryGenre)]++
		}

		a.TopGenres = topShares(genres, a.TrackCount)
		a.TopFamilies = topShares(families, a.TrackCount)
		if len(a.TopFamilies) > 0 {
			a.DominantFamily = a.TopFamilies[0].Genre
			a.Cohesion = a.TopFamilies[0].Share
		}

		if b != nil {
			for key, tg := range targets {
				if tg.playlistID == p.ID {
					a.TargetBucket = b.byKey[key].name
					for id := range seen {
						if k, ok := b.trackKeys[id]; ok && k != key {
							a.Misplaced++
						}
					}
				}
			}
		}
		out = append(out, a)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Managed != out[j].Managed {
			return out[i].Managed
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func topShares(counts map[string]int, total int) []domain.GenreShare {
	shares := make([]domain.GenreShare, 0, len(counts))
	for g, n := range counts {
		share := 0.0
		if total > 0 {
			share = float64(n) / float64(total)
		}
		shares = append(shares, domain.GenreShare{Genre: g, Count: n, Share: share})
	}
	sort.Slice(shares, func(i, j int) bool {
		if shares[i].Count != shares[j].Count {
			return shares[i].Count > shares[j].Count
		}
		return shares[i].Genre < shares[j].Genre
	})
	if len(shares) > topN {
		shares = shares[:topN]
	}
	return shares
}
