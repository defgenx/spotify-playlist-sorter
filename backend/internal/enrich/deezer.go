package enrich

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const deezerBase = "https://api.deezer.com"

// deezerGenreNames maps Deezer's coarse genre labels to genre names the app's families understand.
var deezerGenreNames = map[string]string{
	"rap/hip hop":       "hip hop",
	"electro":           "electronic",
	"dance":             "dance pop",
	"alternative":       "alternative rock",
	"r&b":               "r&b",
	"soul & funk":       "soul",
	"latin music":       "latin",
	"films/games":       "soundtrack",
	"brazilian music":   "brazilian music",
	"african music":     "afropop",
	"asian music":       "asian pop",
	"indian music":      "indian music",
	"kids":              "children's music",
	"variété française": "chanson",
}

// Deezer reads Deezer's public API, which needs no key. Its "related artists" are Deezer's
// equivalent of Spotify's "Fans also like".
type Deezer struct {
	http    *http.Client
	limiter *rate.Limiter

	genresOnce sync.Once
	genres     map[int]string
}

func NewDeezer() *Deezer {
	// Deezer allows 50 requests per 5 seconds.
	return &Deezer{http: &http.Client{Timeout: 15 * time.Second}, limiter: rate.NewLimiter(8, 4)}
}

type deezerArtist struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type deezerError struct {
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (d *Deezer) get(ctx context.Context, path string, out any) error {
	for attempt := 0; ; attempt++ {
		if err := d.limiter.Wait(ctx); err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, deezerBase+path, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", userAgent)
		resp, err := d.http.Do(req)
		if err != nil {
			return err
		}
		var raw json.RawMessage
		err = json.NewDecoder(resp.Body).Decode(&raw)
		resp.Body.Close()
		if err != nil {
			return fmt.Errorf("deezer %s: %w", path, err)
		}
		var e deezerError
		if json.Unmarshal(raw, &e) == nil && e.Error != nil {
			// Code 4 is the quota error: wait out the 5-second window once.
			if e.Error.Code == 4 && attempt == 0 {
				select {
				case <-time.After(5 * time.Second):
					continue
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			return fmt.Errorf("deezer %s: %s", path, e.Error.Message)
		}
		return json.Unmarshal(raw, out)
	}
}

// FindArtist returns the Deezer ID of the artist with exactly this name, or 0.
func (d *Deezer) FindArtist(ctx context.Context, name string) (int, error) {
	var res struct {
		Data []deezerArtist `json:"data"`
	}
	if err := d.get(ctx, "/search/artist?limit=10&q="+url.QueryEscape(name), &res); err != nil {
		return 0, err
	}
	key := NameKey(name)
	for _, a := range res.Data {
		if NameKey(a.Name) == key {
			return a.ID, nil
		}
	}
	return 0, nil
}

// Related returns the names of the artists Deezer relates to this one.
func (d *Deezer) Related(ctx context.Context, id int) ([]string, error) {
	var res struct {
		Data []deezerArtist `json:"data"`
	}
	if err := d.get(ctx, fmt.Sprintf("/artist/%d/related?limit=25", id), &res); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(res.Data))
	for _, a := range res.Data {
		names = append(names, a.Name)
	}
	return names, nil
}

// AlbumGenres returns the genres of the artist's albums as one vote list per album.
func (d *Deezer) AlbumGenres(ctx context.Context, id int) ([][]string, error) {
	genres, err := d.genreNames(ctx)
	if err != nil {
		return nil, err
	}
	var res struct {
		Data []struct {
			GenreID int `json:"genre_id"`
		} `json:"data"`
	}
	if err := d.get(ctx, fmt.Sprintf("/artist/%d/albums?limit=25", id), &res); err != nil {
		return nil, err
	}
	var lists [][]string
	for _, a := range res.Data {
		if g, ok := genres[a.GenreID]; ok {
			lists = append(lists, []string{g})
		}
	}
	return lists, nil
}

func (d *Deezer) genreNames(ctx context.Context) (map[int]string, error) {
	var err error
	d.genresOnce.Do(func() {
		var res struct {
			Data []struct {
				ID   int    `json:"id"`
				Name string `json:"name"`
			} `json:"data"`
		}
		if err = d.get(ctx, "/genre", &res); err != nil {
			return
		}
		d.genres = map[int]string{}
		for _, g := range res.Data {
			name := strings.ToLower(g.Name)
			if g.ID == 0 || name == "all" || name == "tous" {
				continue
			}
			if mapped, ok := deezerGenreNames[name]; ok {
				name = mapped
			}
			d.genres[g.ID] = name
		}
	})
	if err != nil {
		d.genresOnce = sync.Once{} // retry on the next call
		return nil, err
	}
	if d.genres == nil {
		return nil, errors.New("deezer genres unavailable")
	}
	return d.genres, nil
}
