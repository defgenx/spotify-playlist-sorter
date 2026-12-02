export interface Artist {
  id: string;
  name: string;
}

export interface Track {
  id: string;
  name: string;
  artists: Artist[];
  albumName: string;
  albumImage: string;
  primaryGenre: string;
  genreSource?: string;
}

export interface TrackMove {
  trackId: string;
  trackName: string;
  artistName: string;
  albumImage: string;
  genre: string;
  bucket: string;
  fromPlaylist: string;
  fromPlaylistName: string;
  toPlaylist: string;
  toPlaylistName: string;
  reason: string;
}

export interface GenreStat {
  genre: string;
  trackCount: number;
  playlistId: string;
  playlistName: string;
  isNew: boolean;
  excluded: boolean;
  mergedGenres: string[];
}

export interface PlaylistAdoption {
  playlistId: string;
  playlistName: string;
  bucket: string;
}

export interface PlaylistRef {
  id: string;
  name: string;
  reason: string;
}

export interface GenreShare {
  genre: string;
  count: number;
  share: number;
}

export interface PlaylistAssessment {
  playlistId: string;
  name: string;
  managed: boolean;
  assignedGenre: string;
  trackCount: number;
  unmovableItems: number;
  duplicateItems: number;
  likedTracks: number;
  unknownGenre: number;
  topGenres: GenreShare[];
  topFamilies: GenreShare[];
  dominantFamily: string;
  cohesion: number;
  sharedTracks: number;
  targetBucket?: string;
  misplaced: number;
}

// Settings of a kept playlist; all-default means frozen.
export interface KeepSettings {
  clean: boolean;
  fillGenre: string;
  name: string;
  description: string;
}

export interface KeepRule extends KeepSettings {
  playlistId: string;
}

export interface PlaylistUpdate {
  playlistId: string;
  playlistName: string;
  name?: string;
  description?: string;
}

export interface PlanOptions {
  dryRun: boolean;
  refresh?: boolean;
  includeLikedSongs: boolean;
  reworkPlaylistIds: string[];
  reworkAll: boolean;
  keepPlaylistIds: string[];
  keepRules: KeepRule[];
  familiesOnly: boolean;
  maxPlaylists: number;
  minTracksPerPlaylist: number;
  enabledGroups: string[];
  excludedBuckets: string[];
}

export interface SortPlan {
  id: string;
  dryRun: boolean;
  totalLikedTracks: number;
  totalPoolTracks: number;
  inferredGenreTracks: number;
  tracksToAdd: TrackMove[];
  tracksToRemove: TrackMove[];
  duplicatesToCollapse: TrackMove[];
  playlistsToCreate: string[];
  playlistsToAdopt: PlaylistAdoption[];
  playlistsToDelete: PlaylistRef[];
  playlistsToUpdate: PlaylistUpdate[];
  uncategorizedTracks: Track[];
  genreStats: GenreStat[];
  assessments: PlaylistAssessment[];
  groupingSuggestions?: GroupSuggestion[];
}

export interface ExecutionResult {
  success: boolean;
  playlistsCreated: number;
  playlistsAdopted: number;
  playlistsUpdated: number;
  playlistsDeleted: number;
  tracksAdded: number;
  tracksRemoved: number;
  duplicatesRemoved: number;
  errors: { operation: string; playlist?: string; trackId?: string; error: string }[];
}

export interface Playlist {
  id: string;
  name: string;
  description: string;
  ownerId: string;
  trackCount: number;
  imageUrl: string;
  managedByApp: boolean;
  assignedGenre: string;
}

export interface PlaylistsResponse {
  userId: string;
  playlists: Playlist[];
  families: string[];
  genres: string[];
}

export interface GroupSuggestion {
  parentGenre: string;
  childGenres: string[];
  totalTracks: number;
  playlistsToMerge: number;
}

export interface User {
  id: string;
  displayName: string;
  email: string;
  imageUrl: string;
}

export interface ProgressEvent {
  type: 'progress' | 'complete' | 'error' | 'info';
  phase?: string;
  message: string;
  current?: number;
  total?: number;
}

export interface AuthResponse {
  url: string;
}
