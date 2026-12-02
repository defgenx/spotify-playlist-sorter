import { useMemo, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Search, Activity, RefreshCw, ChevronRight, Music, Lock } from 'lucide-react';
import { useQueryClient } from '@tanstack/react-query';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/Card';
import { Button } from '@/components/ui/Button';
import { Badge } from '@/components/ui/Badge';
import { Toggle } from '@/components/ui/Toggle';
import { useAssessPlaylists, usePlaylists } from '@/hooks/useApi';
import { FROZEN, useUIStore } from '@/stores/uiStore';
import { api } from '@/lib/api';
import type { Playlist, PlaylistAssessment } from '@/lib/types';

const MAX_ASSESS = 100;

function pct(n: number) {
  return `${Math.round(n * 100)}%`;
}

function AssessmentDetails({ a }: { a: PlaylistAssessment }) {
  const cohesionColor = a.cohesion >= 0.7 ? 'bg-spotify-green' : a.cohesion >= 0.4 ? 'bg-yellow-500' : 'bg-red-500';
  return (
    <div className="mt-3 pt-3 border-t border-spotify-lightgray/20 space-y-2 text-sm">
      <div className="flex items-center gap-3">
        <span className="text-spotify-lightgray w-28 shrink-0">Cohesion</span>
        <div className="flex-1 h-2 bg-spotify-darkgray rounded-full overflow-hidden">
          <div className={`h-full ${cohesionColor}`} style={{ width: pct(a.cohesion) }} />
        </div>
        <span className="text-white w-40 text-right truncate">
          {a.dominantFamily ? `${pct(a.cohesion)} ${a.dominantFamily}` : 'unknown'}
        </span>
      </div>
      <div className="flex flex-wrap gap-2">
        {a.topGenres.map((g) => (
          <Badge key={g.genre} variant="default">
            {g.genre} · {pct(g.share)}
          </Badge>
        ))}
      </div>
      <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-spotify-lightgray">
        <span>{a.trackCount} tracks</span>
        <span>{a.likedTracks} liked</span>
        {a.unknownGenre > 0 && <span>{a.unknownGenre} without genre</span>}
        {a.duplicateItems > 0 && <span className="text-yellow-400">{a.duplicateItems} duplicate entries</span>}
        {a.sharedTracks > 0 && <span className="text-yellow-400">{a.sharedTracks} also in other assessed playlists</span>}
        {a.unmovableItems > 0 && (
          <span className="text-orange-400">
            {a.unmovableItems} local files/episodes (playlist will never be deleted)
          </span>
        )}
      </div>
    </div>
  );
}

const GENRE_OPTIONS_ID = 'keep-genre-options';
const inputClass =
  'w-full bg-spotify-darkgray text-white rounded px-2 py-1.5 text-sm border border-spotify-gray focus:outline-none focus:border-blue-400';

function KeepPanel({ p }: { p: Playlist }) {
  const settings = useUIStore((s) => s.keepSettings[p.id]) ?? FROZEN;
  const setKeepSettings = useUIStore((s) => s.setKeepSettings);
  const set = (patch: Partial<typeof settings>) => setKeepSettings(p.id, patch);
  const frozen = !settings.clean && !settings.fillGenre && !settings.name && !settings.description;

  return (
    <div className="mt-3 pt-3 border-t border-blue-400/30 space-y-3 text-sm">
      <p className="text-xs text-blue-300">
        {frozen
          ? 'Frozen: never changed, and its songs stay out of the genre playlists.'
          : 'Kept: nothing you put in it is ever removed. Its songs stay out of the genre playlists.'}
      </p>
      <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
        <label className="space-y-1">
          <span className="text-spotify-lightgray">Fill with genre</span>
          <input
            list={GENRE_OPTIONS_ID}
            value={settings.fillGenre}
            onChange={(e) => set({ fillGenre: e.target.value })}
            placeholder="None, e.g. Rock or indie pop"
            className={inputClass}
          />
          <span className="block text-xs text-spotify-lightgray">
            Matching songs (the genre, or any genre of that family) are added here instead of a genre playlist.
          </span>
        </label>
        <label className="flex items-start gap-2 md:pt-6">
          <input
            type="checkbox"
            className="w-4 h-4 mt-0.5 accent-[#60a5fa]"
            checked={settings.clean}
            onChange={(e) => set({ clean: e.target.checked })}
          />
          <span>
            <span className="text-white">Remove duplicate copies</span>
            <span className="block text-xs text-spotify-lightgray">
              Keeps one copy of each repeated song (it moves to the end of the playlist).
            </span>
          </span>
        </label>
        <label className="space-y-1">
          <span className="text-spotify-lightgray">Rename to</span>
          <input
            value={settings.name}
            onChange={(e) => set({ name: e.target.value })}
            placeholder={p.name}
            maxLength={100}
            className={inputClass}
          />
        </label>
        <label className="space-y-1">
          <span className="text-spotify-lightgray">New description</span>
          <input
            value={settings.description}
            onChange={(e) => set({ description: e.target.value })}
            placeholder="Leave empty to keep the current one"
            maxLength={300}
            className={inputClass}
          />
        </label>
      </div>
    </div>
  );
}

export function Playlists() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const { data, isLoading, error } = usePlaylists();
  const assess = useAssessPlaylists();
  const [assessments, setAssessments] = useState<Record<string, PlaylistAssessment>>({});
  const [filter, setFilter] = useState('');
  const [refreshing, setRefreshing] = useState(false);

  const reworkIds = useUIStore((s) => s.reworkPlaylistIds);
  const toggleRework = useUIStore((s) => s.toggleRework);
  const setReworkIds = useUIStore((s) => s.setReworkPlaylistIds);
  const reworkAll = useUIStore((s) => s.reworkAll);
  const setReworkAll = useUIStore((s) => s.setReworkAll);
  const keepIds = useUIStore((s) => s.keepPlaylistIds);
  const toggleKeep = useUIStore((s) => s.toggleKeep);

  const { owned, others, allOwned } = useMemo(() => {
    const list = data?.playlists ?? [];
    const q = filter.trim().toLowerCase();
    const match = (p: Playlist) => !q || p.name.toLowerCase().includes(q);
    return {
      owned: list.filter((p) => p.ownerId === data?.userId && match(p)),
      others: list.filter((p) => p.ownerId !== data?.userId && match(p)),
      allOwned: list.filter((p) => p.ownerId === data?.userId),
    };
  }, [data, filter]);

  const isKept = (p: Playlist) => keepIds.includes(p.id);
  const inScope = (p: Playlist) => !isKept(p) && (reworkAll || p.managedByApp || reworkIds.includes(p.id));
  const ownedUnmanaged = owned.filter((p) => !p.managedByApp && !isKept(p));
  const scopeIds = allOwned.filter(inScope).map((p) => p.id);
  const selectedCount = reworkAll ? allOwned.filter((p) => !isKept(p)).length : reworkIds.length;

  const runAssess = async (ids: string[]) => {
    const unique = [...new Set(ids)].slice(0, MAX_ASSESS);
    if (unique.length === 0) return;
    const result = await assess.mutateAsync(unique);
    setAssessments((prev) => ({ ...prev, ...Object.fromEntries(result.map((a) => [a.playlistId, a])) }));
  };

  const refresh = async () => {
    setRefreshing(true);
    try {
      const fresh = await api.listPlaylists(true);
      queryClient.setQueryData(['playlists'], fresh);
      setAssessments({});
    } finally {
      setRefreshing(false);
    }
  };

  const row = (p: Playlist, canRework: boolean) => {
    const kept = canRework && isKept(p);
    const selected = canRework && inScope(p);
    const a = assessments[p.id];
    return (
      <div
        key={p.id}
        className={`border rounded-lg p-4 transition-all ${
          kept
            ? 'border-blue-400 bg-blue-400/10'
            : selected
              ? 'border-spotify-green bg-spotify-green/10'
              : 'border-spotify-lightgray/30 bg-spotify-darkgray/50'
        }`}
      >
        <div className="flex items-center gap-4">
          <input
            type="checkbox"
            className="w-5 h-5 accent-[#1DB954] disabled:opacity-40"
            checked={selected}
            disabled={!canRework || p.managedByApp || kept || reworkAll}
            title={
              !canRework
                ? 'Only playlists you own can be reworked'
                : kept
                  ? 'Kept playlists are never changed'
                  : reworkAll
                    ? 'All your playlists are in the rework; use Keep to spare this one'
                    : p.managedByApp
                      ? 'Managed playlists are always part of the sort'
                      : 'Include this playlist in the rework'
            }
            onChange={() => toggleRework(p.id)}
          />
          {p.imageUrl ? (
            <img src={p.imageUrl} alt="" className="w-10 h-10 rounded object-cover" />
          ) : (
            <div className="w-10 h-10 rounded bg-spotify-gray flex items-center justify-center">
              <Music className="w-5 h-5 text-spotify-lightgray" />
            </div>
          )}
          <div className="flex-1 min-w-0">
            <div className="flex items-center gap-2">
              <h4 className="text-white font-medium truncate">{p.name}</h4>
              {p.managedByApp && <Badge variant="success">Managed{p.assignedGenre && ` · ${p.assignedGenre}`}</Badge>}
              {kept && <Badge variant="info">Kept</Badge>}
            </div>
            <p className="text-xs text-spotify-lightgray">{p.trackCount} items</p>
          </div>
          {canRework && (
            <Button
              variant={kept ? 'secondary' : 'ghost'}
              size="sm"
              onClick={() => toggleKeep(p.id)}
              className="gap-1"
              title="A kept playlist is never changed, and its songs are not copied into the generated playlists"
            >
              <Lock className="w-4 h-4" />
              {kept ? 'Kept' : 'Keep'}
            </Button>
          )}
          <Button
            variant="ghost"
            size="sm"
            onClick={() => runAssess([p.id])}
            disabled={assess.isPending}
            className="gap-1"
          >
            <Activity className="w-4 h-4" />
            {a ? 'Re-assess' : 'Assess'}
          </Button>
        </div>
        {kept && <KeepPanel p={p} />}
        {a && <AssessmentDetails a={a} />}
      </div>
    );
  };

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-3xl font-bold text-white mb-2">Playlists</h1>
          <p className="text-spotify-lightgray">
            Assess what your playlists contain and choose which ones to fold into a full rework.
          </p>
        </div>
        <Button variant="ghost" onClick={refresh} isLoading={refreshing} className="gap-2">
          <RefreshCw className="w-4 h-4" />
          Refresh
        </Button>
      </div>

      <Card variant="highlighted">
        <CardContent className="p-4 space-y-3">
          <Toggle
            checked={reworkAll}
            onChange={() => setReworkAll(!reworkAll)}
            label="Rework all my playlists — keep only Liked Songs and the playlists marked Keep"
          />
          {reworkAll && (
            <p className="text-sm text-red-400">
              Every playlist you own that is not marked Keep is emptied into the genre playlists and deleted, unless
              it is adopted as one of them. Playlists you follow are never changed.
            </p>
          )}
          <p className="text-sm text-spotify-lightgray">
            Kept playlists never lose a song, and their songs are not added to the genre playlists. Each kept
            playlist has settings to fill it with a genre, remove its duplicate copies, or rename it. Selected playlists join your Liked Songs as the sorting source. Their tracks are redistributed into genre
            playlists so that each song lives in exactly one playlist. A selected playlist that is already mostly one
            genre is kept and becomes that genre's playlist; the others are emptied and deleted.
          </p>
          <div className="flex flex-wrap items-center gap-2">
            <Badge variant={selectedCount > 0 ? 'warning' : 'default'}>
              {selectedCount} selected for rework
            </Badge>
            {keepIds.length > 0 && <Badge variant="info">{keepIds.length} kept</Badge>}
            {!reworkAll && (
              <>
                <Button variant="ghost" size="sm" onClick={() => setReworkIds(ownedUnmanaged.map((p) => p.id))}>
                  Select all owned
                </Button>
                <Button variant="ghost" size="sm" onClick={() => setReworkIds([])}>
                  Clear
                </Button>
              </>
            )}
            <Button
              size="sm"
              onClick={() => runAssess(scopeIds)}
              isLoading={assess.isPending}
              disabled={scopeIds.length === 0}
              className="gap-1"
            >
              <Activity className="w-4 h-4" />
              Assess selected
            </Button>
            <Button size="sm" onClick={() => navigate('/changes')} className="gap-1 ml-auto">
              Preview rework
              <ChevronRight className="w-4 h-4" />
            </Button>
          </div>
          {assess.error && <p className="text-red-500 text-sm">{(assess.error as Error).message}</p>}
        </CardContent>
      </Card>

      <datalist id={GENRE_OPTIONS_ID}>
        {[...new Set([...(data?.families ?? []), ...(data?.genres ?? []).slice(0, 200)])].map((g) => (
          <option key={g} value={g} />
        ))}
      </datalist>

      <div className="relative">
        <Search className="w-4 h-4 text-spotify-lightgray absolute left-3 top-1/2 -translate-y-1/2" />
        <input
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
          placeholder="Filter playlists"
          className="w-full bg-spotify-darkgray text-white rounded-lg pl-9 pr-3 py-2 border border-spotify-gray focus:outline-none focus:border-spotify-green"
        />
      </div>

      {isLoading && <p className="text-spotify-lightgray">Loading playlists… (the first load fetches your library)</p>}
      {error && <p className="text-red-500">{(error as Error).message}</p>}

      {owned.length > 0 && (
        <Card>
          <CardHeader>
            <CardTitle>Your playlists ({owned.length})</CardTitle>
          </CardHeader>
          <CardContent className="space-y-3">{owned.map((p) => row(p, true))}</CardContent>
        </Card>
      )}

      {others.length > 0 && (
        <Card>
          <CardHeader>
            <CardTitle>Followed playlists ({others.length})</CardTitle>
            <p className="text-sm text-spotify-lightgray mt-1">You can assess these, but not rework them.</p>
          </CardHeader>
          <CardContent className="space-y-3">{others.map((p) => row(p, false))}</CardContent>
        </Card>
      )}
    </div>
  );
}
