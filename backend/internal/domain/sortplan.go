package domain

import "time"

// PlanOptions drives plan generation. See docs/SORTING.md for the semantics of each field.
type PlanOptions struct {
	IncludeLikedSongs    bool            `json:"includeLikedSongs"`
	ReworkPlaylistIDs    []string        `json:"reworkPlaylistIds"`
	ReworkAll            bool            `json:"reworkAll"`
	KeepPlaylistIDs      []string        `json:"keepPlaylistIds"`
	KeepRules            []KeepRule      `json:"keepRules"`
	FamiliesOnly         bool            `json:"familiesOnly"`
	MaxPlaylists         int             `json:"maxPlaylists"`
	MinTracksPerPlaylist int             `json:"minTracksPerPlaylist"`
	EnabledGroups        map[string]bool `json:"enabledGroups"`
	ExcludedBuckets      map[string]bool `json:"excludedBuckets"`
}

// KeepRule configures one kept playlist; the zero value (only PlaylistID set) leaves it frozen.
type KeepRule struct {
	PlaylistID  string `json:"playlistId"`
	Clean       bool   `json:"clean"`
	FillGenre   string `json:"fillGenre"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// PlaylistUpdate renames a playlist and/or replaces its description; empty fields are left as they are.
type PlaylistUpdate struct {
	PlaylistID   string `json:"playlistId"`
	PlaylistName string `json:"playlistName"`
	Name         string `json:"name,omitempty"`
	Description  string `json:"description,omitempty"`
}

type SortPlan struct {
	ID        string      `json:"id"`
	CreatedAt time.Time   `json:"createdAt"`
	DryRun    bool        `json:"dryRun"`
	Options   PlanOptions `json:"options"`

	TotalLikedTracks int `json:"totalLikedTracks"`
	// TotalPoolTracks is the number of distinct tracks being sorted (liked + managed + reworked playlists).
	TotalPoolTracks int `json:"totalPoolTracks"`
	// InferredGenreTracks counts pool tracks whose genre was inferred rather than given by Spotify.
	InferredGenreTracks int `json:"inferredGenreTracks"`

	TracksToAdd    []TrackMove `json:"tracksToAdd"`
	TracksToRemove []TrackMove `json:"tracksToRemove"`
	// DuplicatesToCollapse lists tracks repeated inside a playlist they belong to; each is removed then re-added once.
	DuplicatesToCollapse []TrackMove        `json:"duplicatesToCollapse"`
	PlaylistsToCreate    []string           `json:"playlistsToCreate"`
	PlaylistsToAdopt     []PlaylistAdoption `json:"playlistsToAdopt"`
	PlaylistsToDelete    []PlaylistRef      `json:"playlistsToDelete"`
	PlaylistsToUpdate    []PlaylistUpdate   `json:"playlistsToUpdate"`

	UncategorizedTracks []Track              `json:"uncategorizedTracks"`
	GenreStats          []GenreStat          `json:"genreStats"`
	Assessments         []PlaylistAssessment `json:"assessments"`
	EnabledGroups       map[string]bool      `json:"enabledGroups"`
}

type TrackMove struct {
	TrackID          string `json:"trackId"`
	TrackName        string `json:"trackName"`
	ArtistName       string `json:"artistName"`
	AlbumImage       string `json:"albumImage"`
	Genre            string `json:"genre"`
	Bucket           string `json:"bucket"`
	FromPlaylist     string `json:"fromPlaylist"`
	FromPlaylistName string `json:"fromPlaylistName"`
	// ToPlaylist is empty when the target playlist is created by this plan; Bucket then names it.
	ToPlaylist     string `json:"toPlaylist"`
	ToPlaylistName string `json:"toPlaylistName"`
	Reason         string `json:"reason"`
}

// PlaylistAdoption turns an existing user playlist into the managed playlist of a bucket.
type PlaylistAdoption struct {
	PlaylistID   string `json:"playlistId"`
	PlaylistName string `json:"playlistName"`
	Description  string `json:"description"`
	Bucket       string `json:"bucket"`
}

type PlaylistRef struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// GenreStat describes one target playlist ("bucket") of the plan.
type GenreStat struct {
	Genre        string   `json:"genre"`
	TrackCount   int      `json:"trackCount"`
	PlaylistID   string   `json:"playlistId"`
	PlaylistName string   `json:"playlistName"`
	IsNew        bool     `json:"isNew"`
	Excluded     bool     `json:"excluded"`
	MergedGenres []string `json:"mergedGenres"`
}

type GenreShare struct {
	Genre string  `json:"genre"`
	Count int     `json:"count"`
	Share float64 `json:"share"`
}

// PlaylistAssessment summarises what a playlist actually contains.
type PlaylistAssessment struct {
	PlaylistID     string       `json:"playlistId"`
	Name           string       `json:"name"`
	Managed        bool         `json:"managed"`
	AssignedGenre  string       `json:"assignedGenre"`
	TrackCount     int          `json:"trackCount"`
	UnmovableItems int          `json:"unmovableItems"`
	DuplicateItems int          `json:"duplicateItems"`
	LikedTracks    int          `json:"likedTracks"`
	UnknownGenre   int          `json:"unknownGenre"`
	TopGenres      []GenreShare `json:"topGenres"`
	TopFamilies    []GenreShare `json:"topFamilies"`
	DominantFamily string       `json:"dominantFamily"`
	Cohesion       float64      `json:"cohesion"`
	// SharedTracks counts tracks also present in another assessed playlist.
	SharedTracks int `json:"sharedTracks"`
	// TargetBucket and Misplaced are only set when the assessment comes from a plan.
	TargetBucket string `json:"targetBucket,omitempty"`
	Misplaced    int    `json:"misplaced"`
}

type ExecutionResult struct {
	Success           bool             `json:"success"`
	PlaylistsCreated  int              `json:"playlistsCreated"`
	PlaylistsAdopted  int              `json:"playlistsAdopted"`
	PlaylistsUpdated  int              `json:"playlistsUpdated"`
	PlaylistsDeleted  int              `json:"playlistsDeleted"`
	TracksAdded       int              `json:"tracksAdded"`
	TracksRemoved     int              `json:"tracksRemoved"`
	DuplicatesRemoved int              `json:"duplicatesRemoved"`
	Errors            []ExecutionError `json:"errors"`
}

type ExecutionError struct {
	Operation string `json:"operation"`
	TrackID   string `json:"trackId,omitempty"`
	Playlist  string `json:"playlist,omitempty"`
	Error     string `json:"error"`
}
