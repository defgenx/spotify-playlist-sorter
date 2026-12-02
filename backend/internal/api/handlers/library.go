package handlers

import (
	"context"
	"net/http"
	"sort"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"github.com/adelvecchio/spotify-playlist-sorter/internal/genre"
	"github.com/adelvecchio/spotify-playlist-sorter/internal/service"
	"github.com/adelvecchio/spotify-playlist-sorter/internal/session"
	spotifyClient "github.com/adelvecchio/spotify-playlist-sorter/internal/spotify"
)

const maxAssessPlaylists = 100

// LibraryHandler serves library analysis and playlist assessment.
type LibraryHandler struct {
	spotifyClient  *spotifyClient.Client
	sessionStore   *session.Store
	libraryService *service.LibraryService
}

func NewLibraryHandler(spotifyClient *spotifyClient.Client, sessionStore *session.Store, libraryService *service.LibraryService) *LibraryHandler {
	return &LibraryHandler{spotifyClient: spotifyClient, sessionStore: sessionStore, libraryService: libraryService}
}

// GetAnalysis analyzes the user's liked songs. ?refresh=true bypasses the library cache.
func (h *LibraryHandler) GetAnalysis(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Minute)
	defer cancel()
	userID, client, ok := userClient(c, ctx, h.spotifyClient, h.sessionStore)
	if !ok {
		return
	}

	snap, err := h.libraryService.Snapshot(ctx, client, userID, c.Query("refresh") == "true")
	if err != nil {
		log.Error().Err(err).Msg("Failed to analyze library")
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to analyze library: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, snap.Analysis())
}

// ListPlaylists returns the user's playlists without their tracks.
func (h *LibraryHandler) ListPlaylists(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Minute)
	defer cancel()
	userID, client, ok := userClient(c, ctx, h.spotifyClient, h.sessionStore)
	if !ok {
		return
	}

	snap, err := h.libraryService.Snapshot(ctx, client, userID, c.Query("refresh") == "true")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load playlists: " + err.Error()})
		return
	}
	analysis := snap.Analysis()
	c.JSON(http.StatusOK, gin.H{
		"userId":    userID,
		"playlists": analysis.Playlists,
		"families":  genre.GetAllParentGenres(),
		"genres":    genresByCount(analysis.GenreDistribution),
	})
}

type assessRequest struct {
	PlaylistIDs []string `json:"playlistIds" binding:"required"`
}

// AssessPlaylists loads the given playlists and describes their genre make-up.
func (h *LibraryHandler) AssessPlaylists(c *gin.Context) {
	var req assessRequest
	if err := c.ShouldBindJSON(&req); err != nil || len(req.PlaylistIDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "playlistIds is required"})
		return
	}
	if len(req.PlaylistIDs) > maxAssessPlaylists {
		c.JSON(http.StatusBadRequest, gin.H{"error": "too many playlists; assess at most 100 at a time"})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Minute)
	defer cancel()
	userID, client, ok := userClient(c, ctx, h.spotifyClient, h.sessionStore)
	if !ok {
		return
	}

	snap, err := h.libraryService.Snapshot(ctx, client, userID, false)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to assess playlists: " + err.Error()})
		return
	}
	// Some playlists (e.g. Spotify-curated ones) cannot be read by apps; assess the rest.
	warning := ""
	if err := h.libraryService.LoadPlaylists(ctx, client, snap, req.PlaylistIDs); err != nil {
		log.Warn().Err(err).Msg("Some playlists could not be loaded")
		warning = err.Error()
	}
	c.JSON(http.StatusOK, gin.H{"assessments": snap.Assess(req.PlaylistIDs), "warning": warning})
}

// genresByCount returns the library's genres, most frequent first.
func genresByCount(dist map[string]int) []string {
	out := make([]string, 0, len(dist))
	for g := range dist {
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool {
		if dist[out[i]] != dist[out[j]] {
			return dist[out[i]] > dist[out[j]]
		}
		return out[i] < out[j]
	})
	return out
}
