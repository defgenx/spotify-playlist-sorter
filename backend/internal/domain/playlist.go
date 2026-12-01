package domain

import (
	"fmt"
	"html"
	"regexp"
	"strings"
)

const ManagedTag = "[Managed by SpotifyPlaylistSorter]"

// genreTagRegex matches the "[genre:...]" marker written next to ManagedTag.
var genreTagRegex = regexp.MustCompile(`\[genre:([^\]]+)\]`)

type Playlist struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Description   string `json:"description"`
	OwnerID       string `json:"ownerId"`
	TrackCount    int    `json:"trackCount"`
	ImageURL      string `json:"imageUrl"`
	ManagedByApp  bool   `json:"managedByApp"`
	AssignedGenre string `json:"assignedGenre"`
	// TrackIDs keeps playlist order and repeats; it is only filled once the playlist's items were fetched.
	TrackIDs []string `json:"-"`
	// UnmovableItems counts local files and podcast episodes, which the sorter cannot move.
	UnmovableItems int  `json:"unmovableItems"`
	TracksLoaded   bool `json:"tracksLoaded"`
}

func (p *Playlist) IsManagedByApp() bool {
	return p.ManagedByApp
}

// IsOwnedBy reports whether userID can modify the playlist.
func (p *Playlist) IsOwnedBy(userID string) bool {
	return p.OwnerID == userID
}

// ParseManagedDescription reports whether a description carries ManagedTag and,
// if present, the genre recorded in its "[genre:...]" marker.
func ParseManagedDescription(description string) (managed bool, genre string) {
	// Spotify returns descriptions HTML-escaped ("r&b" comes back as "r&amp;b").
	description = html.UnescapeString(description)
	if !strings.Contains(description, ManagedTag) {
		return false, ""
	}
	if m := genreTagRegex.FindStringSubmatch(description); m != nil {
		return true, strings.TrimSpace(m[1])
	}
	return true, ""
}

// ManagedDescription builds the description written on playlists the app manages.
// prefix is kept so adopting a user playlist preserves its existing text.
func ManagedDescription(prefix, genre string) string {
	prefix = html.UnescapeString(prefix)
	prefix = genreTagRegex.ReplaceAllString(prefix, "")
	prefix = strings.TrimSpace(strings.ReplaceAll(prefix, ManagedTag, ""))
	tags := fmt.Sprintf("%s [genre:%s]", ManagedTag, genre)
	if prefix == "" {
		return tags
	}
	// Spotify caps descriptions at 300 characters; the tags must survive truncation.
	if max := 300 - len(tags) - 1; len(prefix) > max {
		prefix = strings.TrimSpace(prefix[:max])
	}
	return prefix + " " + tags
}
