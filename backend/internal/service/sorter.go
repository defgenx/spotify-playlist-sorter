package service

import (
	"context"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/zmb3/spotify/v2"

	"github.com/adelvecchio/spotify-playlist-sorter/internal/domain"
	"github.com/adelvecchio/spotify-playlist-sorter/internal/planner"
)

// planTTL bounds how long a previewed plan can still be executed.
const planTTL = 30 * time.Minute

// SorterService generates sort plans and keeps the latest one per user for execution.
type SorterService struct {
	libraryService *LibraryService

	mu    sync.Mutex
	plans map[string]*domain.SortPlan // userID -> latest plan
}

func NewSorterService(libraryService *LibraryService) *SorterService {
	return &SorterService{libraryService: libraryService, plans: map[string]*domain.SortPlan{}}
}

// GeneratePlan computes a plan from the (cached) library and remembers it for execution.
func (s *SorterService) GeneratePlan(ctx context.Context, client *spotify.Client, userID string,
	opts domain.PlanOptions, dryRun, refresh bool) (*domain.SortPlan, *Snapshot, error) {

	snap, err := s.libraryService.Snapshot(ctx, client, userID, refresh)
	if err != nil {
		return nil, nil, err
	}
	load := append(append([]string{}, opts.ReworkPlaylistIDs...), opts.KeepPlaylistIDs...)
	for _, r := range opts.KeepRules {
		load = append(load, r.PlaylistID)
	}
	if opts.ReworkAll {
		load = append(load, snap.OwnedPlaylistIDs()...)
	}
	// Any playlist that fails to load aborts the plan: a missing kept playlist would break the one-playlist-per-song guarantee.
	if len(load) > 0 {
		if err := s.libraryService.LoadPlaylists(ctx, client, snap, load); err != nil {
			return nil, nil, err
		}
	}

	plan := planner.Build(snap.PlannerInput(), opts)
	plan.DryRun = dryRun

	s.mu.Lock()
	s.plans[userID] = plan
	s.mu.Unlock()

	log.Info().
		Str("userID", userID).
		Str("planID", plan.ID).
		Int("pool", plan.TotalPoolTracks).
		Int("buckets", len(plan.GenreStats)).
		Int("add", len(plan.TracksToAdd)).
		Int("remove", len(plan.TracksToRemove)).
		Int("collapse", len(plan.DuplicatesToCollapse)).
		Int("create", len(plan.PlaylistsToCreate)).
		Int("adopt", len(plan.PlaylistsToAdopt)).
		Int("delete", len(plan.PlaylistsToDelete)).
		Msg("Sort plan generated")
	return plan, snap, nil
}

// TakePlan returns the user's stored plan if it matches planID and is still fresh, and forgets it.
func (s *SorterService) TakePlan(userID, planID string) (*domain.SortPlan, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	plan, ok := s.plans[userID]
	if !ok || plan.ID != planID || time.Since(plan.CreatedAt) > planTTL {
		return nil, false
	}
	delete(s.plans, userID)
	return plan, true
}
