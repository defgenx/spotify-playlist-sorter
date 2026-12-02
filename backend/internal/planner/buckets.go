package planner

import (
	"sort"

	"github.com/adelvecchio/spotify-playlist-sorter/internal/domain"
	"github.com/adelvecchio/spotify-playlist-sorter/internal/genre"
)

// FallbackBucket receives tracks without a genre and genres folded away by the playlist cap.
const FallbackBucket = "Other"

// legacyFallbackNames are managed playlist names that map onto FallbackBucket.
var legacyFallbackNames = map[string]bool{"uncategorized": true}

var fallbackKey = genre.NormalizeGenre(FallbackBucket)

type bucket struct {
	key     string
	name    string
	tracks  []string
	sources map[string]bool // primary genres merged into this bucket
}

// bucketing is the outcome of assigning every pool track to exactly one bucket.
type bucketing struct {
	byKey     map[string]*bucket
	trackKeys map[string]string // trackID -> bucket key
	pinned    map[string]bool   // bucket keys filling a kept playlist; never folded away
}

func bucketKey(name string) string {
	key := genre.NormalizeGenre(name)
	if legacyFallbackNames[key] {
		return fallbackKey
	}
	return key
}

// parentKey returns the key of the family a bucket folds into, or "" when the
// bucket already is a family (or has no known family).
func parentKey(b *bucket) string {
	parent := genre.GetParentGenre(b.name)
	pk := bucketKey(parent)
	if pk == b.key {
		return ""
	}
	return pk
}

// assignBuckets maps each track to a bucket, then folds buckets until the
// MinTracksPerPlaylist and MaxPlaylists constraints hold. A track whose genre or family
// matches a pinned name (key -> display name) goes to that bucket first.
func assignBuckets(tracks []domain.Track, opts domain.PlanOptions, pinned map[string]string) *bucketing {
	b := &bucketing{byKey: map[string]*bucket{}, trackKeys: map[string]string{}, pinned: map[string]bool{}}
	for key := range pinned {
		b.pinned[key] = true
	}

	for _, t := range tracks {
		name := FallbackBucket
		if t.PrimaryGenre != "" {
			name = genre.ApplyGrouping(t.PrimaryGenre, opts.EnabledGroups)
			if opts.FamiliesOnly {
				name = familyOf(t.PrimaryGenre)
			}
			if n, ok := pinned[bucketKey(t.PrimaryGenre)]; ok {
				name = n
			} else if n, ok := pinned[bucketKey(genre.GetParentGenre(t.PrimaryGenre))]; ok {
				name = n
			}
		} else if n, ok := pinned[fallbackKey]; ok {
			name = n
		}
		key := bucketKey(name)
		if key == fallbackKey {
			name = FallbackBucket
		}
		bk := b.get(key, name)
		bk.tracks = append(bk.tracks, t.ID)
		if t.PrimaryGenre != "" {
			bk.sources[t.PrimaryGenre] = true
		}
		b.trackKeys[t.ID] = key
	}

	excluded := excludedKeys(opts.ExcludedBuckets)

	if opts.MinTracksPerPlaylist > 1 {
		for {
			small := b.smallestFoldable(excluded, opts.MinTracksPerPlaylist)
			if small == nil {
				break
			}
			b.foldStep(small, excluded)
		}
	}

	if opts.MaxPlaylists > 0 {
		for b.activeCount(excluded) > opts.MaxPlaylists {
			small := b.smallestFoldable(excluded, 0)
			if small == nil {
				break // only the fallback bucket is left
			}
			b.foldStep(small, excluded)
		}
	}

	return b
}

// familyOf returns the genre's family, or FallbackBucket when it belongs to none.
func familyOf(g string) string {
	if f := genre.GetParentGenre(g); genre.IsFamily(f) {
		return f
	}
	return FallbackBucket
}

func excludedKeys(names map[string]bool) map[string]bool {
	keys := make(map[string]bool, len(names))
	for name, on := range names {
		if on {
			keys[bucketKey(name)] = true
		}
	}
	return keys
}

func (b *bucketing) get(key, name string) *bucket {
	bk, ok := b.byKey[key]
	if !ok {
		bk = &bucket{key: key, name: name, sources: map[string]bool{}}
		b.byKey[key] = bk
	}
	return bk
}

func (b *bucketing) activeCount(excluded map[string]bool) int {
	n := 0
	for key := range b.byKey {
		if !excluded[key] {
			n++
		}
	}
	return n
}

// smallestFoldable returns the smallest non-fallback, non-excluded bucket, restricted to
// buckets under `below` tracks when below > 0. Ties break on key for determinism.
func (b *bucketing) smallestFoldable(excluded map[string]bool, below int) *bucket {
	var best *bucket
	for key, bk := range b.byKey {
		if key == fallbackKey || excluded[key] || b.pinned[key] {
			continue
		}
		if below > 0 && len(bk.tracks) >= below {
			continue
		}
		if best == nil || len(bk.tracks) < len(best.tracks) ||
			(len(bk.tracks) == len(best.tracks) && key < best.key) {
			best = bk
		}
	}
	return best
}

// foldStep removes one bucket from the active set. A sub-genre folds into its family;
// a family first absorbs its remaining sub-genres before it falls into FallbackBucket,
// so a large family is never dumped into "Other" piecemeal.
func (b *bucketing) foldStep(small *bucket, excluded map[string]bool) {
	if pk := parentKey(small); pk != "" && !excluded[pk] {
		parentName := genre.GetParentGenre(small.name)
		b.merge(small, b.get(pk, parentName))
		return
	}

	var sibling *bucket
	for key, bk := range b.byKey {
		if key == small.key || key == fallbackKey || excluded[key] || b.pinned[key] {
			continue
		}
		if parentKey(bk) == small.key {
			if sibling == nil || len(bk.tracks) < len(sibling.tracks) ||
				(len(bk.tracks) == len(sibling.tracks) && key < sibling.key) {
				sibling = bk
			}
		}
	}
	if sibling != nil {
		b.merge(sibling, small)
		return
	}
	b.merge(small, b.get(fallbackKey, FallbackBucket))
}

func (b *bucketing) merge(from, into *bucket) {
	into.tracks = append(into.tracks, from.tracks...)
	for g := range from.sources {
		into.sources[g] = true
	}
	for _, id := range from.tracks {
		b.trackKeys[id] = into.key
	}
	delete(b.byKey, from.key)
}

// sortedKeys returns bucket keys by descending size, then key.
func (b *bucketing) sortedKeys() []string {
	keys := make([]string, 0, len(b.byKey))
	for k := range b.byKey {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		ni, nj := len(b.byKey[keys[i]].tracks), len(b.byKey[keys[j]].tracks)
		if ni != nj {
			return ni > nj
		}
		return keys[i] < keys[j]
	})
	return keys
}
