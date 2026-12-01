import { useMutation, useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { selectPlanOptions, useUIStore } from '@/stores/uiStore';

export function usePlaylists() {
  return useQuery({
    queryKey: ['playlists'],
    queryFn: () => api.listPlaylists(),
    staleTime: 5 * 60 * 1000,
  });
}

export function useAssessPlaylists() {
  return useMutation({
    mutationFn: (ids: string[]) => api.assessPlaylists(ids),
  });
}

export function useCreateSortPlan() {
  return useMutation({
    mutationFn: (opts: { refresh?: boolean } | void) =>
      api.createSortPlan({ ...selectPlanOptions(useUIStore.getState()), ...(opts ?? {}) }),
  });
}

export function useExecuteSortPlan() {
  return useMutation({
    mutationFn: (planId: string) => api.executeSortPlan(planId, useUIStore.getState().isDryRun),
  });
}
