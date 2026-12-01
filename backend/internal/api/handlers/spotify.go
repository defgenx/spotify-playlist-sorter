package handlers

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"
	"github.com/zmb3/spotify/v2"

	"github.com/adelvecchio/spotify-playlist-sorter/internal/api/middleware"
	"github.com/adelvecchio/spotify-playlist-sorter/internal/session"
	spotifyClient "github.com/adelvecchio/spotify-playlist-sorter/internal/spotify"
)

// userClient returns the caller's user ID and a Spotify client with a fresh token,
// persisting a refreshed token in the session. It writes the error response itself.
func userClient(c *gin.Context, ctx context.Context, sc *spotifyClient.Client, store *session.Store) (string, *spotify.Client, bool) {
	userID, ok := middleware.GetUserID(c)
	sess, ok2 := middleware.GetSession(c)
	if !ok || !ok2 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Not authenticated"})
		return "", nil, false
	}

	token, err := sc.TokenSource(ctx, sess.Token).Token()
	if err != nil {
		log.Error().Err(err).Msg("Failed to refresh token")
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Failed to refresh token"})
		return "", nil, false
	}
	if token.AccessToken != sess.Token.AccessToken {
		if sessionID, err := c.Cookie(middleware.SessionCookieName); err == nil {
			_ = store.Update(sessionID, token)
		}
	}
	return userID, sc.NewSpotifyClient(ctx, token), true
}
