package handlers

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"github.com/adelvecchio/spotify-playlist-sorter/internal/domain"
	"github.com/adelvecchio/spotify-playlist-sorter/internal/genre"
	"github.com/adelvecchio/spotify-playlist-sorter/internal/service"
	"github.com/adelvecchio/spotify-playlist-sorter/internal/session"
	spotifyClient "github.com/adelvecchio/spotify-playlist-sorter/internal/spotify"
)

// SortHandler serves plan generation and execution.
type SortHandler struct {
	spotifyClient   *spotifyClient.Client
	sessionStore    *session.Store
	sorterService   *service.SorterService
	executorService *service.ExecutorService
}

func NewSortHandler(
	spotifyClient *spotifyClient.Client,
	sessionStore *session.Store,
	sorterService *service.SorterService,
	executorService *service.ExecutorService,
) *SortHandler {
	return &SortHandler{
		spotifyClient:   spotifyClient,
		sessionStore:    sessionStore,
		sorterService:   sorterService,
		executorService: executorService,
	}
}

// GeneratePlanRequest is documented in docs/API.md.
type GeneratePlanRequest struct {
	DryRun               bool              `json:"dryRun"`
	Refresh              bool              `json:"refresh"`
	IncludeLikedSongs    *bool             `json:"includeLikedSongs"`
	ReworkPlaylistIDs    []string          `json:"reworkPlaylistIds"`
	ReworkAll            bool              `json:"reworkAll"`
	KeepPlaylistIDs      []string          `json:"keepPlaylistIds"`
	KeepRules            []domain.KeepRule `json:"keepRules"`
	FamiliesOnly         bool              `json:"familiesOnly"`
	MaxPlaylists         int               `json:"maxPlaylists"`
	MinTracksPerPlaylist int               `json:"minTracksPerPlaylist"`
	EnabledGroups        []string          `json:"enabledGroups"`
	ExcludedBuckets      []string          `json:"excludedBuckets"`
	// DisabledPlaylists is the former name of ExcludedBuckets.
	DisabledPlaylists []string `json:"disabledPlaylists"`
}

func (r GeneratePlanRequest) options() domain.PlanOptions {
	opts := domain.PlanOptions{
		IncludeLikedSongs:    r.IncludeLikedSongs == nil || *r.IncludeLikedSongs,
		ReworkPlaylistIDs:    r.ReworkPlaylistIDs,
		ReworkAll:            r.ReworkAll,
		KeepPlaylistIDs:      r.KeepPlaylistIDs,
		KeepRules:            make([]domain.KeepRule, 0, len(r.KeepRules)),
		FamiliesOnly:         r.FamiliesOnly,
		MaxPlaylists:         max(r.MaxPlaylists, 0),
		MinTracksPerPlaylist: max(r.MinTracksPerPlaylist, 0),
		EnabledGroups:        map[string]bool{},
		ExcludedBuckets:      map[string]bool{},
	}
	for _, k := range r.KeepRules {
		if k.PlaylistID == "" {
			continue
		}
		k.FillGenre = strings.TrimSpace(k.FillGenre)
		k.Name = strings.TrimSpace(k.Name)
		k.Description = strings.TrimSpace(strings.ReplaceAll(k.Description, "\n", " "))
		opts.KeepRules = append(opts.KeepRules, k)
	}
	for _, g := range r.EnabledGroups {
		opts.EnabledGroups[g] = true
	}
	for _, b := range append(r.ExcludedBuckets, r.DisabledPlaylists...) {
		opts.ExcludedBuckets[b] = true
	}
	return opts
}

type GeneratePlanResponse struct {
	*domain.SortPlan
	GroupingSuggestions []genre.GroupSuggestion `json:"groupingSuggestions"`
}

// GeneratePlan previews the changes a sort would make and stores the plan for execution.
func (h *SortHandler) GeneratePlan(c *gin.Context) {
	var req GeneratePlanRequest
	if c.Request.ContentLength != 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body: " + err.Error()})
			return
		}
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Minute)
	defer cancel()
	userID, client, ok := userClient(c, ctx, h.spotifyClient, h.sessionStore)
	if !ok {
		return
	}

	plan, snap, err := h.sorterService.GeneratePlan(ctx, client, userID, req.options(), req.DryRun, req.Refresh)
	if err != nil {
		log.Error().Err(err).Msg("Failed to generate sort plan")
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate sort plan: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, GeneratePlanResponse{SortPlan: plan, GroupingSuggestions: snap.Analysis().GroupingSuggestions})
}

type ExecutePlanRequest struct {
	PlanID string `json:"planId" binding:"required"`
	DryRun bool   `json:"dryRun"`
}

// ExecutePlan applies a previously generated plan. Progress streams over /api/events.
func (h *SortHandler) ExecutePlan(c *gin.Context) {
	var req ExecutePlanRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "planId is required"})
		return
	}

	// Execution must not stop halfway because the browser tab went away.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 30*time.Minute)
	defer cancel()
	userID, client, ok := userClient(c, ctx, h.spotifyClient, h.sessionStore)
	if !ok {
		return
	}

	plan, ok := h.sorterService.TakePlan(userID, req.PlanID)
	if !ok {
		c.JSON(http.StatusConflict, gin.H{"error": "Plan expired or superseded; generate a new plan"})
		return
	}
	plan.DryRun = req.DryRun

	result, err := h.executorService.ExecuteSortPlan(ctx, client, plan, userID)
	if err != nil {
		log.Error().Err(err).Msg("Failed to execute sort plan")
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to execute sort plan: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, result)
}
