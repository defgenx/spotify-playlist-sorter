package spotify

import (
	"context"
	"fmt"
	"strings"

	"github.com/zmb3/spotify/v2"
	spotifyauth "github.com/zmb3/spotify/v2/auth"
	"golang.org/x/oauth2"
	"golang.org/x/time/rate"

	"github.com/adelvecchio/spotify-playlist-sorter/internal/domain"
)

type Client struct {
	auth         *spotifyauth.Authenticator
	rateLimiter  *rate.Limiter
	clientID     string
	clientSecret string
}

func NewClient(clientID, clientSecret, redirectURL string) *Client {
	auth := spotifyauth.New(
		spotifyauth.WithClientID(clientID),
		spotifyauth.WithClientSecret(clientSecret),
		spotifyauth.WithRedirectURL(redirectURL),
		spotifyauth.WithScopes(
			spotifyauth.ScopeUserLibraryRead,
			spotifyauth.ScopePlaylistReadPrivate,
			spotifyauth.ScopePlaylistReadCollaborative,
			spotifyauth.ScopePlaylistModifyPublic,
			spotifyauth.ScopePlaylistModifyPrivate,
			spotifyauth.ScopeUserReadPrivate,
			spotifyauth.ScopeUserReadEmail,
		),
	)

	return &Client{
		auth:         auth,
		rateLimiter:  rate.NewLimiter(rate.Limit(2), 5), // 2 requests/sec with burst of 5
		clientID:     clientID,
		clientSecret: clientSecret,
	}
}

func (c *Client) GetAuthURL(state string) string {
	return c.auth.AuthURL(state)
}

func (c *Client) Exchange(ctx context.Context, code string) (*oauth2.Token, error) {
	return c.auth.Exchange(ctx, code)
}

func (c *Client) NewSpotifyClient(ctx context.Context, token *oauth2.Token) *spotify.Client {
	httpClient := c.auth.Client(ctx, token)
	// WithRetry makes the SDK honour Spotify's 429 Retry-After instead of failing the request.
	return spotify.New(httpClient, spotify.WithRetry(true))
}

func (c *Client) TokenSource(ctx context.Context, token *oauth2.Token) oauth2.TokenSource {
	// Create OAuth2 config manually
	cfg := &oauth2.Config{
		ClientID:     c.clientID,
		ClientSecret: c.clientSecret,
		Endpoint: oauth2.Endpoint{
			AuthURL:  spotifyauth.AuthURL,
			TokenURL: spotifyauth.TokenURL,
		},
	}
	return cfg.TokenSource(ctx, token)
}

// Rate limited wrapper for API calls
func (c *Client) withRateLimit(ctx context.Context) error {
	return c.rateLimiter.Wait(ctx)
}

// FetchAllLikedSongs fetches all liked songs with pagination
func (c *Client) FetchAllLikedSongs(ctx context.Context, client *spotify.Client, progressFn func(current, total int)) ([]domain.Track, error) {
	var allTracks []domain.Track
	limit := 50
	offset := 0

	// First request to get total
	if err := c.withRateLimit(ctx); err != nil {
		return nil, err
	}

	page, err := client.CurrentUsersTracks(ctx, spotify.Limit(limit), spotify.Offset(offset))
	if err != nil {
		return nil, fmt.Errorf("failed to fetch liked songs: %w", err)
	}

	total := int(page.Total)

	for _, item := range page.Tracks {
		allTracks = append(allTracks, convertSavedTrack(item))
	}

	if progressFn != nil {
		progressFn(len(allTracks), total)
	}

	// Fetch remaining pages
	for offset = limit; offset < total; offset += limit {
		if err := c.withRateLimit(ctx); err != nil {
			return nil, err
		}

		page, err := client.CurrentUsersTracks(ctx, spotify.Limit(limit), spotify.Offset(offset))
		if err != nil {
			return nil, fmt.Errorf("failed to fetch liked songs at offset %d: %w", offset, err)
		}

		for _, item := range page.Tracks {
			allTracks = append(allTracks, convertSavedTrack(item))
		}

		if progressFn != nil {
			progressFn(len(allTracks), total)
		}
	}

	return allTracks, nil
}

// FetchAllPlaylists fetches all user playlists with pagination
func (c *Client) FetchAllPlaylists(ctx context.Context, client *spotify.Client, userID string) ([]domain.Playlist, error) {
	var allPlaylists []domain.Playlist
	limit := 50
	offset := 0

	for {
		if err := c.withRateLimit(ctx); err != nil {
			return nil, err
		}

		page, err := client.CurrentUsersPlaylists(ctx, spotify.Limit(limit), spotify.Offset(offset))
		if err != nil {
			return nil, fmt.Errorf("failed to fetch playlists: %w", err)
		}

		for _, p := range page.Playlists {
			playlist := domain.Playlist{
				ID:          p.ID.String(),
				Name:        p.Name,
				Description: p.Description,
				OwnerID:     p.Owner.ID,
				TrackCount:  int(p.Tracks.Total),
			}

			if len(p.Images) > 0 {
				playlist.ImageURL = p.Images[0].URL
			}

			if managed, genre := domain.ParseManagedDescription(p.Description); managed {
				playlist.ManagedByApp = true
				playlist.AssignedGenre = genre
				if genre == "" {
					// Playlists created before the genre marker existed are named after their genre.
					playlist.AssignedGenre = strings.ToLower(strings.TrimSpace(p.Name))
				}
			}

			allPlaylists = append(allPlaylists, playlist)
		}

		if page.Next == "" {
			break
		}
		offset += limit
	}

	return allPlaylists, nil
}

// PlaylistItems is the content of a playlist as the sorter sees it.
type PlaylistItems struct {
	// TrackIDs keeps playlist order and repeats.
	TrackIDs []string
	Tracks   []domain.Track
	// Unmovable counts local files and podcast episodes.
	Unmovable int
}

// FetchPlaylistTracks fetches every item of a playlist.
func (c *Client) FetchPlaylistTracks(ctx context.Context, client *spotify.Client, playlistID string) (*PlaylistItems, error) {
	items := &PlaylistItems{}
	seen := map[string]bool{}
	limit := 100
	offset := 0

	for {
		if err := c.withRateLimit(ctx); err != nil {
			return nil, err
		}

		page, err := client.GetPlaylistItems(ctx, spotify.ID(playlistID), spotify.Limit(limit), spotify.Offset(offset))
		if err != nil {
			return nil, fmt.Errorf("failed to fetch playlist tracks: %w", err)
		}

		for _, item := range page.Items {
			t := item.Track.Track
			if t == nil || t.ID == "" || item.IsLocal {
				items.Unmovable++
				continue
			}
			id := t.ID.String()
			items.TrackIDs = append(items.TrackIDs, id)
			if !seen[id] {
				seen[id] = true
				items.Tracks = append(items.Tracks, convertFullTrack(t))
			}
		}

		if page.Next == "" {
			break
		}
		offset += limit
	}

	return items, nil
}

// BatchFetchArtists fetches artists in batches of 50
func (c *Client) BatchFetchArtists(ctx context.Context, client *spotify.Client, artistIDs []spotify.ID) (map[string]*spotify.FullArtist, error) {
	result := make(map[string]*spotify.FullArtist)

	for i := 0; i < len(artistIDs); i += 50 {
		end := i + 50
		if end > len(artistIDs) {
			end = len(artistIDs)
		}
		batch := artistIDs[i:end]

		if err := c.withRateLimit(ctx); err != nil {
			return nil, err
		}

		artists, err := client.GetArtists(ctx, batch...)
		if err != nil {
			return nil, fmt.Errorf("failed to fetch artists: %w", err)
		}

		for _, artist := range artists {
			if artist != nil {
				result[artist.ID.String()] = artist
			}
		}
	}

	return result, nil
}

// CreatePlaylist creates a new playlist; description must already carry the managed tags.
// RelatedArtists returns Spotify's "Fans also like" artists, with their genres.
func (c *Client) RelatedArtists(ctx context.Context, client *spotify.Client, artistID string) ([]spotify.FullArtist, error) {
	if err := c.withRateLimit(ctx); err != nil {
		return nil, err
	}
	return client.GetRelatedArtists(ctx, spotify.ID(artistID))
}

func (c *Client) CreatePlaylist(ctx context.Context, client *spotify.Client, userID, name, description string, public bool) (*spotify.FullPlaylist, error) {
	if err := c.withRateLimit(ctx); err != nil {
		return nil, err
	}
	return client.CreatePlaylistForUser(ctx, userID, name, description, public, false)
}

// UpdatePlaylistDescription replaces a playlist's description.
func (c *Client) UpdatePlaylistDescription(ctx context.Context, client *spotify.Client, playlistID, description string) error {
	if err := c.withRateLimit(ctx); err != nil {
		return err
	}
	if err := client.ChangePlaylistDescription(ctx, spotify.ID(playlistID), description); err != nil {
		return fmt.Errorf("failed to update playlist description: %w", err)
	}
	return nil
}

// UpdatePlaylistDetails renames a playlist and/or replaces its description; empty values are skipped.
func (c *Client) UpdatePlaylistDetails(ctx context.Context, client *spotify.Client, playlistID, name, description string) error {
	if name != "" {
		if err := c.withRateLimit(ctx); err != nil {
			return err
		}
		if err := client.ChangePlaylistName(ctx, spotify.ID(playlistID), name); err != nil {
			return fmt.Errorf("failed to rename playlist: %w", err)
		}
	}
	if description != "" {
		return c.UpdatePlaylistDescription(ctx, client, playlistID, description)
	}
	return nil
}

// AddTracksToPlaylist adds tracks in batches of 100
func (c *Client) AddTracksToPlaylist(ctx context.Context, client *spotify.Client, playlistID string, trackIDs []spotify.ID) error {
	for i := 0; i < len(trackIDs); i += 100 {
		end := i + 100
		if end > len(trackIDs) {
			end = len(trackIDs)
		}
		batch := trackIDs[i:end]

		if err := c.withRateLimit(ctx); err != nil {
			return err
		}

		_, err := client.AddTracksToPlaylist(ctx, spotify.ID(playlistID), batch...)
		if err != nil {
			return fmt.Errorf("failed to add tracks to playlist: %w", err)
		}
	}

	return nil
}

// RemoveTracksFromPlaylist removes every occurrence of the tracks, in batches of 100.
func (c *Client) RemoveTracksFromPlaylist(ctx context.Context, client *spotify.Client, playlistID string, trackIDs []spotify.ID) error {
	for i := 0; i < len(trackIDs); i += 100 {
		end := min(i+100, len(trackIDs))
		if err := c.withRateLimit(ctx); err != nil {
			return err
		}
		if _, err := client.RemoveTracksFromPlaylist(ctx, spotify.ID(playlistID), trackIDs[i:end]...); err != nil {
			return fmt.Errorf("failed to remove tracks from playlist: %w", err)
		}
	}
	return nil
}

// GetCurrentUser returns the current user's profile
func (c *Client) GetCurrentUser(ctx context.Context, client *spotify.Client) (*spotify.PrivateUser, error) {
	if err := c.withRateLimit(ctx); err != nil {
		return nil, err
	}

	return client.CurrentUser(ctx)
}

// DeletePlaylist deletes a playlist
func (c *Client) DeletePlaylist(ctx context.Context, client *spotify.Client, playlistID string) error {
	if err := c.withRateLimit(ctx); err != nil {
		return err
	}

	err := client.UnfollowPlaylist(ctx, spotify.ID(playlistID))
	if err != nil {
		return fmt.Errorf("failed to delete playlist: %w", err)
	}

	return nil
}

func convertSavedTrack(st spotify.SavedTrack) domain.Track {
	t := convertFullTrack(&st.FullTrack)
	t.Liked = true
	return t
}

func convertFullTrack(ft *spotify.FullTrack) domain.Track {
	track := domain.Track{
		ID:        ft.ID.String(),
		Name:      ft.Name,
		Duration:  int(ft.Duration),
		AlbumName: ft.Album.Name,
	}
	if len(ft.Album.Images) > 0 {
		track.AlbumImage = ft.Album.Images[0].URL
	}
	for _, a := range ft.Artists {
		track.Artists = append(track.Artists, domain.Artist{
			ID:   a.ID.String(),
			Name: a.Name,
		})
	}
	return track
}
