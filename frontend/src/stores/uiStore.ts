import { create } from 'zustand';
import { persist } from 'zustand/middleware';
import type { PlanOptions } from '@/lib/types';

const toggle = (list: string[], item: string) =>
  list.includes(item) ? list.filter((x) => x !== item) : [...list, item];

interface UIState {
  isDryRun: boolean;
  toggleDryRun: () => void;
  setDryRun: (value: boolean) => void;

  enabledGroups: string[];
  toggleGroup: (group: string) => void;
  enableAllGroups: (groups: string[]) => void;
  disableAllGroups: () => void;

  // Bucket names left out of sorting (persisted under its former name).
  disabledPlaylists: string[];
  togglePlaylist: (bucket: string) => void;
  enableAllPlaylists: () => void;

  maxPlaylists: number;
  setMaxPlaylists: (n: number) => void;
  minTracksPerPlaylist: number;
  setMinTracksPerPlaylist: (n: number) => void;
  includeLikedSongs: boolean;
  setIncludeLikedSongs: (value: boolean) => void;

  reworkPlaylistIds: string[];
  toggleRework: (id: string) => void;
  setReworkPlaylistIds: (ids: string[]) => void;

  // Rework every owned playlist except the kept ones.
  reworkAll: boolean;
  setReworkAll: (value: boolean) => void;
  keepPlaylistIds: string[];
  toggleKeep: (id: string) => void;
}

export const useUIStore = create<UIState>()(
  persist(
    (set) => ({
      isDryRun: true,
      toggleDryRun: () => set((s) => ({ isDryRun: !s.isDryRun })),
      setDryRun: (value) => set({ isDryRun: value }),

      enabledGroups: [],
      toggleGroup: (group) => set((s) => ({ enabledGroups: toggle(s.enabledGroups, group) })),
      enableAllGroups: (groups) => set({ enabledGroups: groups }),
      disableAllGroups: () => set({ enabledGroups: [] }),

      disabledPlaylists: [],
      togglePlaylist: (bucket) => set((s) => ({ disabledPlaylists: toggle(s.disabledPlaylists, bucket) })),
      enableAllPlaylists: () => set({ disabledPlaylists: [] }),

      maxPlaylists: 0,
      setMaxPlaylists: (n) => set({ maxPlaylists: Math.max(0, Math.floor(n) || 0) }),
      minTracksPerPlaylist: 0,
      setMinTracksPerPlaylist: (n) => set({ minTracksPerPlaylist: Math.max(0, Math.floor(n) || 0) }),
      includeLikedSongs: true,
      setIncludeLikedSongs: (value) => set({ includeLikedSongs: value }),

      reworkPlaylistIds: [],
      toggleRework: (id) => set((s) => ({ reworkPlaylistIds: toggle(s.reworkPlaylistIds, id) })),
      setReworkPlaylistIds: (ids) => set({ reworkPlaylistIds: ids }),

      reworkAll: false,
      setReworkAll: (value) => set({ reworkAll: value }),
      keepPlaylistIds: [],
      toggleKeep: (id) =>
        set((s) => ({
          keepPlaylistIds: toggle(s.keepPlaylistIds, id),
          reworkPlaylistIds: s.reworkPlaylistIds.filter((x) => x !== id),
        })),
    }),
    { name: 'ui-storage' }
  )
);

export function selectPlanOptions(s: UIState): PlanOptions {
  return {
    dryRun: s.isDryRun,
    includeLikedSongs: s.includeLikedSongs,
    reworkPlaylistIds: s.reworkPlaylistIds,
    reworkAll: s.reworkAll,
    keepPlaylistIds: s.keepPlaylistIds,
    maxPlaylists: s.maxPlaylists,
    minTracksPerPlaylist: s.minTracksPerPlaylist,
    enabledGroups: s.enabledGroups,
    excludedBuckets: s.disabledPlaylists,
  };
}
