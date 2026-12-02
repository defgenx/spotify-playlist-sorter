package domain

type Track struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Artists      []Artist `json:"artists"`
	AlbumName    string   `json:"albumName"`
	AlbumImage   string   `json:"albumImage"`
	Duration     int      `json:"duration"` // milliseconds
	PrimaryGenre string   `json:"primaryGenre"`
	InPlaylists  []string `json:"inPlaylists"` // Playlist IDs
	Liked        bool     `json:"liked"`
	// GenreSource names where an inferred PrimaryGenre came from; empty when Spotify provided it.
	GenreSource string `json:"genreSource,omitempty"`
}

// FirstArtistName returns the primary artist's name, or "" for tracks without artists.
func (t *Track) FirstArtistName() string {
	if len(t.Artists) == 0 {
		return ""
	}
	return t.Artists[0].Name
}

type Artist struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Genres []string `json:"genres"`
}
