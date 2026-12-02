// Package enrich infers genres for artists Spotify gives none, from their collaborators and from
// similar artists ("Fans also like"). The chain is described in docs/SORTING.md.
package enrich

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/zmb3/spotify/v2"
)

const userAgent = "SpotifyPlaylistSorter/1.0"

// Source labels, shown to the user next to an inferred genre.
const (
	SourceCollaborators  = "collaborators"
	SourceSpotifyRelated = "Spotify fans also like"
	SourceLastFMTags     = "Last.fm tags"
	SourceLastFMSimilar  = "Last.fm similar artists"
	SourceDeezerRelated  = "Deezer fans also like"
	SourceDeezerAlbums   = "Deezer album genres"
)

// Artist is an artist Spotify returned no genres for.
type Artist struct {
	ID   string
	Name string
	// Collaborators holds the genres of each artist sharing a track with this one.
	Collaborators [][]string
}

// Known is what the library already knows: genres by normalised artist name (see NameKey),
// and the genre vocabulary used to filter free-form tags.
type Known struct {
	ByName     map[string][]string
	Vocabulary map[string]bool
}

// RelatedFunc fetches Spotify's related artists; nil disables that source.
type RelatedFunc func(ctx context.Context, artistID string) ([]spotify.FullArtist, error)

type Enricher struct {
	deezer *Deezer // nil when external lookups are disabled
	lastfm *LastFM // nil without an API key
	cache  *Cache

	spotifyRelatedOff atomic.Bool
}

func New(external bool, lastfmKey string, cache *Cache) *Enricher {
	e := &Enricher{cache: cache}
	if external {
		e.deezer = NewDeezer()
		if lastfmKey != "" {
			e.lastfm = NewLastFM(lastfmKey)
		}
	}
	return e
}

// Infer resolves the given artists, using the cache first. Artists left unresolved because ctx
// ended are not returned, so they are retried later.
func (e *Enricher) Infer(ctx context.Context, artists []Artist, known Known, related RelatedFunc,
	progress func(done, total int)) map[string]Result {

	out := map[string]Result{}
	var todo []Artist
	for _, a := range artists {
		if r, ok := e.cache.Get(a.ID); ok {
			out[a.ID] = r
		} else {
			todo = append(todo, a)
		}
	}
	if len(todo) == 0 {
		return out
	}

	var (
		mu   sync.Mutex
		done atomic.Int32
		wg   sync.WaitGroup
		jobs = make(chan Artist)
	)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for a := range jobs {
				r, ok := e.inferOne(ctx, a, known, related)
				if ok {
					e.cache.Put(a.ID, r)
					mu.Lock()
					out[a.ID] = r
					mu.Unlock()
				}
				n := int(done.Add(1))
				if progress != nil {
					progress(n, len(todo))
				}
				if n%25 == 0 {
					e.save()
				}
			}
		}()
	}
	for _, a := range todo {
		if ctx.Err() != nil {
			break
		}
		jobs <- a
	}
	close(jobs)
	wg.Wait()
	e.save()
	return out
}

func (e *Enricher) save() {
	if err := e.cache.Save(); err != nil {
		log.Warn().Err(err).Msg("Failed to save genre cache")
	}
}

// inferOne tries each source in order; ok is false when the lookup was interrupted.
func (e *Enricher) inferOne(ctx context.Context, a Artist, known Known, related RelatedFunc) (Result, bool) {
	res := func(genres []string, source string) (Result, bool) {
		return Result{Name: a.Name, Genres: genres, Source: source, CheckedAt: time.Now()}, true
	}
	if g := Vote(a.Collaborators); len(g) > 0 {
		return res(g, SourceCollaborators)
	}
	byName := func(names []string) []string {
		lists := make([][]string, 0, len(names))
		for _, n := range names {
			if g := known.ByName[NameKey(n)]; len(g) > 0 {
				lists = append(lists, g)
			}
		}
		return Vote(lists)
	}

	if related != nil && !e.spotifyRelatedOff.Load() {
		artists, err := related(ctx, a.ID)
		switch {
		case err == nil:
			lists := make([][]string, 0, len(artists))
			for _, r := range artists {
				lists = append(lists, r.Genres)
			}
			if g := Vote(lists); len(g) > 0 {
				return res(g, SourceSpotifyRelated)
			}
		case unavailable(err):
			if !e.spotifyRelatedOff.Swap(true) {
				log.Info().Err(err).Msg("Spotify related artists unavailable for this app; using other sources")
			}
		case ctx.Err() != nil:
			return Result{}, false
		default:
			log.Debug().Err(err).Str("artist", a.Name).Msg("Spotify related artists failed")
		}
	}

	if e.lastfm != nil {
		if tags, err := e.lastfm.TopTags(ctx, a.Name, known.Vocabulary); err == nil && len(tags) > 0 {
			return res(tags, SourceLastFMTags)
		} else if ctx.Err() != nil {
			return Result{}, false
		}
		if names, err := e.lastfm.Similar(ctx, a.Name); err == nil {
			if g := byName(names); len(g) > 0 {
				return res(g, SourceLastFMSimilar)
			}
		} else if ctx.Err() != nil {
			return Result{}, false
		}
	}

	if e.deezer != nil {
		id, err := e.deezer.FindArtist(ctx, a.Name)
		if ctx.Err() != nil {
			return Result{}, false
		}
		if err == nil && id != 0 {
			if names, err := e.deezer.Related(ctx, id); err == nil {
				if g := byName(names); len(g) > 0 {
					return res(g, SourceDeezerRelated)
				}
			}
			if lists, err := e.deezer.AlbumGenres(ctx, id); err == nil {
				if g := Vote(lists); len(g) > 0 {
					return res(g, SourceDeezerAlbums)
				}
			}
		}
		if ctx.Err() != nil {
			return Result{}, false
		}
	}
	return res(nil, "")
}

// unavailable reports a Spotify error meaning the endpoint is closed to this app, not a transient failure.
func unavailable(err error) bool {
	var se spotify.Error
	if errors.As(err, &se) {
		return se.Status == http.StatusForbidden || se.Status == http.StatusNotFound || se.Status == http.StatusGone
	}
	// Errors with an empty body are plain strings carrying the status.
	msg := err.Error()
	return strings.Contains(msg, "HTTP 403") || strings.Contains(msg, "HTTP 404") || strings.Contains(msg, "HTTP 410")
}
