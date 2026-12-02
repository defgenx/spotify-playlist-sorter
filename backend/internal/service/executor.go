package service

import (
	"context"
	"fmt"

	"github.com/rs/zerolog/log"
	"github.com/zmb3/spotify/v2"

	"github.com/adelvecchio/spotify-playlist-sorter/internal/domain"
	spotifyClient "github.com/adelvecchio/spotify-playlist-sorter/internal/spotify"
	"github.com/adelvecchio/spotify-playlist-sorter/internal/sse"
)

// ExecutorService applies sort plans to Spotify.
type ExecutorService struct {
	spotifyClient  *spotifyClient.Client
	libraryService *LibraryService
	broadcaster    *sse.Broadcaster
}

func NewExecutorService(client *spotifyClient.Client, libraryService *LibraryService, broadcaster *sse.Broadcaster) *ExecutorService {
	return &ExecutorService{spotifyClient: client, libraryService: libraryService, broadcaster: broadcaster}
}

// run tracks what failed so later steps never drop a track whose new home could not be written.
type run struct {
	result      *domain.ExecutionResult
	created     map[string]string // bucket -> new playlist ID
	failedAdds  map[string]bool   // trackID
	unsafeLists map[string]bool   // playlist IDs that must not be deleted
}

func (r *run) fail(op, playlist, trackID string, err error) {
	log.Error().Err(err).Str("op", op).Str("playlist", playlist).Msg("Execution step failed")
	r.result.Errors = append(r.result.Errors, domain.ExecutionError{Operation: op, Playlist: playlist, TrackID: trackID, Error: err.Error()})
}

func targetID(r *run, m domain.TrackMove) string {
	if m.ToPlaylist != "" {
		return m.ToPlaylist
	}
	return r.created[m.Bucket]
}

// ExecuteSortPlan applies the plan in an order that never loses a track:
// create → adopt → update details → add → remove → collapse duplicates → delete emptied playlists.
func (s *ExecutorService) ExecuteSortPlan(ctx context.Context, client *spotify.Client, plan *domain.SortPlan, userID string) (*domain.ExecutionResult, error) {
	log.Info().Str("planID", plan.ID).Str("userID", userID).Msg("Executing sort plan")
	r := &run{
		result:      &domain.ExecutionResult{Success: true, Errors: []domain.ExecutionError{}},
		created:     map[string]string{},
		failedAdds:  map[string]bool{},
		unsafeLists: map[string]bool{},
	}

	if plan.DryRun {
		s.broadcaster.SendComplete(userID, "Dry run mode - no changes were made")
		return r.result, nil
	}
	defer s.libraryService.Invalidate(userID)

	s.createPlaylists(ctx, client, plan, userID, r)
	s.adoptPlaylists(ctx, client, plan, userID, r)
	s.updatePlaylists(ctx, client, plan, userID, r)
	s.addTracks(ctx, client, plan.TracksToAdd, userID, r)
	s.removeTracks(ctx, client, plan.TracksToRemove, userID, r)
	s.collapseDuplicates(ctx, client, plan.DuplicatesToCollapse, userID, r)
	s.deletePlaylists(ctx, client, plan.PlaylistsToDelete, userID, r)

	if err := ctx.Err(); err != nil {
		r.fail("execute", "", "", err)
	}
	r.result.Success = len(r.result.Errors) == 0

	res := r.result
	msg := fmt.Sprintf("Sort complete: %d playlists created, %d adopted, %d updated, %d deleted, %d tracks added, %d removed, %d duplicates cleaned",
		res.PlaylistsCreated, res.PlaylistsAdopted, res.PlaylistsUpdated, res.PlaylistsDeleted, res.TracksAdded, res.TracksRemoved, res.DuplicatesRemoved)
	if !res.Success {
		msg += fmt.Sprintf(" (%d errors)", len(res.Errors))
	}
	s.broadcaster.SendComplete(userID, msg)
	log.Info().Str("planID", plan.ID).Bool("success", res.Success).Int("errors", len(res.Errors)).Msg(msg)
	return res, nil
}

func (s *ExecutorService) createPlaylists(ctx context.Context, client *spotify.Client, plan *domain.SortPlan, userID string, r *run) {
	for i, bucket := range plan.PlaylistsToCreate {
		s.broadcaster.SendProgress(userID, sse.PhaseCreatingPlaylists, i+1, len(plan.PlaylistsToCreate),
			fmt.Sprintf("Creating playlist %s...", bucket))
		desc := domain.ManagedDescription(fmt.Sprintf("Automatically organized %s tracks.", bucket), bucket)
		p, err := s.spotifyClient.CreatePlaylist(ctx, client, userID, bucket, desc, false)
		if err != nil {
			r.fail("create_playlist", bucket, "", err)
			continue
		}
		r.created[bucket] = p.ID.String()
		r.result.PlaylistsCreated++
	}
}

func (s *ExecutorService) adoptPlaylists(ctx context.Context, client *spotify.Client, plan *domain.SortPlan, userID string, r *run) {
	for _, a := range plan.PlaylistsToAdopt {
		s.broadcaster.SendInfo(userID, fmt.Sprintf("Adopting %s as the %s playlist", a.PlaylistName, a.Bucket))
		// A failed retag is not fatal: tracks still land correctly, only the next run won't recognise the playlist.
		if err := s.spotifyClient.UpdatePlaylistDescription(ctx, client, a.PlaylistID, a.Description); err != nil {
			r.fail("adopt_playlist", a.PlaylistID, "", err)
			continue
		}
		r.result.PlaylistsAdopted++
	}
}

func (s *ExecutorService) updatePlaylists(ctx context.Context, client *spotify.Client, plan *domain.SortPlan, userID string, r *run) {
	for _, u := range plan.PlaylistsToUpdate {
		s.broadcaster.SendInfo(userID, fmt.Sprintf("Updating details of %s", u.PlaylistName))
		if err := s.spotifyClient.UpdatePlaylistDetails(ctx, client, u.PlaylistID, u.Name, u.Description); err != nil {
			r.fail("update_playlist", u.PlaylistID, "", err)
			continue
		}
		r.result.PlaylistsUpdated++
	}
}

func (s *ExecutorService) addTracks(ctx context.Context, client *spotify.Client, moves []domain.TrackMove, userID string, r *run) {
	byPlaylist := map[string][]domain.TrackMove{}
	var order []string
	for _, m := range moves {
		pid := targetID(r, m)
		if pid == "" { // target creation failed
			r.markFailed(m)
			continue
		}
		if _, ok := byPlaylist[pid]; !ok {
			order = append(order, pid)
		}
		byPlaylist[pid] = append(byPlaylist[pid], m)
	}

	done := 0
	for _, pid := range order {
		ms := byPlaylist[pid]
		s.broadcaster.SendProgress(userID, sse.PhaseAddingTracks, done, len(moves),
			fmt.Sprintf("Adding %d tracks to %s...", len(ms), ms[0].ToPlaylistName))
		if err := s.spotifyClient.AddTracksToPlaylist(ctx, client, pid, ids(ms)); err != nil {
			r.fail("add_tracks", pid, "", err)
			for _, m := range ms {
				r.markFailed(m)
			}
		} else {
			r.result.TracksAdded += len(ms)
		}
		done += len(ms)
	}
}

func (r *run) markFailed(m domain.TrackMove) {
	r.failedAdds[m.TrackID] = true
	if m.FromPlaylist != "" {
		r.unsafeLists[m.FromPlaylist] = true
	}
}

func (s *ExecutorService) removeTracks(ctx context.Context, client *spotify.Client, moves []domain.TrackMove, userID string, r *run) {
	byPlaylist := map[string][]domain.TrackMove{}
	var order []string
	for _, m := range moves {
		if r.failedAdds[m.TrackID] {
			r.unsafeLists[m.FromPlaylist] = true
			continue
		}
		if _, ok := byPlaylist[m.FromPlaylist]; !ok {
			order = append(order, m.FromPlaylist)
		}
		byPlaylist[m.FromPlaylist] = append(byPlaylist[m.FromPlaylist], m)
	}

	done := 0
	for _, pid := range order {
		ms := byPlaylist[pid]
		s.broadcaster.SendProgress(userID, sse.PhaseRemovingTracks, done, len(moves),
			fmt.Sprintf("Removing %d tracks from %s...", len(ms), ms[0].FromPlaylistName))
		if err := s.spotifyClient.RemoveTracksFromPlaylist(ctx, client, pid, ids(ms)); err != nil {
			r.fail("remove_tracks", pid, "", err)
			r.unsafeLists[pid] = true
		} else {
			r.result.TracksRemoved += len(ms)
		}
		done += len(ms)
	}
}

// collapseDuplicates removes every copy of a repeated track, then adds a single one back.
func (s *ExecutorService) collapseDuplicates(ctx context.Context, client *spotify.Client, moves []domain.TrackMove, userID string, r *run) {
	byPlaylist := map[string][]domain.TrackMove{}
	var order []string
	for _, m := range moves {
		pid := targetID(r, m)
		if _, ok := byPlaylist[pid]; !ok {
			order = append(order, pid)
		}
		byPlaylist[pid] = append(byPlaylist[pid], m)
	}
	for _, pid := range order {
		ms := byPlaylist[pid]
		s.broadcaster.SendInfo(userID, fmt.Sprintf("Removing duplicates of %d tracks in %s...", len(ms), ms[0].ToPlaylistName))
		if err := s.spotifyClient.RemoveTracksFromPlaylist(ctx, client, pid, ids(ms)); err != nil {
			r.fail("collapse_duplicates", pid, "", err)
			continue
		}
		if err := s.spotifyClient.AddTracksToPlaylist(ctx, client, pid, ids(ms)); err != nil {
			// The tracks are now missing from this playlist; report each one so it can be re-added by hand.
			for _, m := range ms {
				r.fail("collapse_duplicates_readd", pid, m.TrackID, err)
			}
			continue
		}
		r.result.DuplicatesRemoved += len(ms)
	}
}

func (s *ExecutorService) deletePlaylists(ctx context.Context, client *spotify.Client, refs []domain.PlaylistRef, userID string, r *run) {
	for _, ref := range refs {
		if r.unsafeLists[ref.ID] {
			s.broadcaster.SendInfo(userID, fmt.Sprintf("Keeping %s: some of its tracks could not be moved", ref.Name))
			continue
		}
		s.broadcaster.SendInfo(userID, fmt.Sprintf("Deleting emptied playlist %s", ref.Name))
		if err := s.spotifyClient.DeletePlaylist(ctx, client, ref.ID); err != nil {
			r.fail("delete_playlist", ref.ID, "", err)
			continue
		}
		r.result.PlaylistsDeleted++
	}
}

func ids(moves []domain.TrackMove) []spotify.ID {
	out := make([]spotify.ID, len(moves))
	for i, m := range moves {
		out[i] = spotify.ID(m.TrackID)
	}
	return out
}
