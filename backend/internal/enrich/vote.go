package enrich

import (
	"sort"
	"strings"
	"unicode"

	"github.com/adelvecchio/spotify-playlist-sorter/internal/genre"
)

// maxInferredGenres bounds how many genres an inferred artist gets.
const maxInferredGenres = 3

// Vote picks the genres shared by a group of artists: each list counts once per genre. With three or
// more voting artists a genre needs two votes, so one outlier cannot decide.
func Vote(lists [][]string) []string {
	counts := map[string]int{}
	voters := 0
	for _, l := range lists {
		seen := map[string]bool{}
		for _, g := range l {
			g = strings.ToLower(strings.TrimSpace(g))
			if g == "" || seen[g] {
				continue
			}
			seen[g] = true
			counts[g]++
		}
		if len(seen) > 0 {
			voters++
		}
	}
	if voters == 0 {
		return nil
	}
	minVotes := 1
	if voters >= 3 {
		minVotes = 2
	}
	var out []string
	for g, n := range counts {
		if n >= minVotes {
			out = append(out, g)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if counts[out[i]] != counts[out[j]] {
			return counts[out[i]] > counts[out[j]]
		}
		return out[i] < out[j]
	})
	if len(out) > maxInferredGenres {
		out = out[:maxInferredGenres]
	}
	return out
}

// NameKey normalises an artist name for matching across services.
func NameKey(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// IsGenreTag reports whether a free-form tag (e.g. from Last.fm) names a genre: it is a known
// genre, or it contains a genre family keyword. Tags like "seen live" or "80s" are rejected.
func IsGenreTag(tag string, vocabulary map[string]bool) bool {
	t := strings.ToLower(strings.TrimSpace(tag))
	if t == "" {
		return false
	}
	if vocabulary[t] {
		return true
	}
	return genre.GetParentGenre(t) != t
}
