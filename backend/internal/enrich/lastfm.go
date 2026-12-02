package enrich

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"golang.org/x/time/rate"
)

const lastfmBase = "https://ws.audioscrobbler.com/2.0/"

// minTagCount drops Last.fm tags applied by too few listeners (counts are relative, 0-100).
const minTagCount = 10

// LastFM reads Last.fm's API; it needs a free API key (LASTFM_API_KEY).
type LastFM struct {
	key     string
	http    *http.Client
	limiter *rate.Limiter
}

func NewLastFM(key string) *LastFM {
	return &LastFM{key: key, http: &http.Client{Timeout: 15 * time.Second}, limiter: rate.NewLimiter(4, 2)}
}

func (l *LastFM) call(ctx context.Context, method, artist string, out any) error {
	if err := l.limiter.Wait(ctx); err != nil {
		return err
	}
	q := url.Values{
		"method": {method}, "artist": {artist}, "api_key": {l.key},
		"format": {"json"}, "autocorrect": {"1"}, "limit": {"25"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, lastfmBase+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := l.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var raw json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return fmt.Errorf("last.fm %s: %w", method, err)
	}
	var e struct {
		Error   int    `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &e) == nil && e.Error != 0 {
		if e.Error == 6 { // artist not found
			return nil
		}
		return fmt.Errorf("last.fm %s: %s", method, e.Message)
	}
	return json.Unmarshal(raw, out)
}

// TopTags returns the artist's genre tags, most applied first.
func (l *LastFM) TopTags(ctx context.Context, artist string, vocabulary map[string]bool) ([]string, error) {
	var res struct {
		TopTags struct {
			Tag []struct {
				Name  string `json:"name"`
				Count int    `json:"count"`
			} `json:"tag"`
		} `json:"toptags"`
	}
	if err := l.call(ctx, "artist.gettoptags", artist, &res); err != nil {
		return nil, err
	}
	var out []string
	for _, t := range res.TopTags.Tag {
		if t.Count >= minTagCount && IsGenreTag(t.Name, vocabulary) {
			out = append(out, t.Name)
			if len(out) == maxInferredGenres {
				break
			}
		}
	}
	return out, nil
}

// Similar returns the names of similar artists, most similar first.
func (l *LastFM) Similar(ctx context.Context, artist string) ([]string, error) {
	var res struct {
		Similar struct {
			Artist []struct {
				Name string `json:"name"`
			} `json:"artist"`
		} `json:"similarartists"`
	}
	if err := l.call(ctx, "artist.getsimilar", artist, &res); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(res.Similar.Artist))
	for _, a := range res.Similar.Artist {
		names = append(names, a.Name)
	}
	return names, nil
}
