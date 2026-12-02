import { useEffect, useRef, useState } from 'react';
import { Link } from 'react-router-dom';
import { AlertTriangle, Play, Layers, ListMusic, SlidersHorizontal, Trash2, Recycle, CheckCircle2, Pencil } from 'lucide-react';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/Card';
import { Button } from '@/components/ui/Button';
import { Badge } from '@/components/ui/Badge';
import { Toggle } from '@/components/ui/Toggle';
import { ChangeSummary } from '@/components/changes/ChangeSummary';
import { ChangeDiff } from '@/components/changes/ChangeDiff';
import { LiveLog } from '@/components/progress/LiveLog';
import { useCreateSortPlan, useExecuteSortPlan } from '@/hooks/useApi';
import { useUIStore } from '@/stores/uiStore';
import { useSSE } from '@/hooks/useSSE';
import type { ExecutionResult, SortPlan } from '@/lib/types';

function NumberField({ label, hint, value, onChange }: { label: string; hint: string; value: number; onChange: (n: number) => void }) {
  return (
    <label className="block">
      <span className="text-white text-sm font-medium">{label}</span>
      <input
        type="number"
        min={0}
        value={value || ''}
        placeholder="No limit"
        onChange={(e) => onChange(Number(e.target.value))}
        className="mt-1 w-full bg-spotify-darkgray text-white rounded-lg px-3 py-2 border border-spotify-gray focus:outline-none focus:border-spotify-green"
      />
      <span className="text-xs text-spotify-lightgray">{hint}</span>
    </label>
  );
}

export function Changes() {
  const [plan, setPlan] = useState<SortPlan | null>(null);
  const [result, setResult] = useState<ExecutionResult | null>(null);
  const [execError, setExecError] = useState<string | null>(null);
  const [sseEndpoint, setSseEndpoint] = useState<string | null>(null);
  // The plan to execute once the progress stream is open; a ref so it fires exactly once.
  const pendingRef = useRef<string | null>(null);
  const [isStarting, setIsStarting] = useState(false);

  const ui = useUIStore();
  const createPlan = useCreateSortPlan();
  const executePlan = useExecuteSortPlan();

  // Settings changed since the preview was computed: the plan no longer matches them.
  const [planKey, setPlanKey] = useState('');
  const currentKey = JSON.stringify([
    ui.enabledGroups, ui.disabledPlaylists, ui.maxPlaylists, ui.minTracksPerPlaylist, ui.includeLikedSongs, ui.reworkPlaylistIds,
    ui.reworkAll, ui.keepPlaylistIds, ui.keepSettings, ui.familiesOnly,
  ]);
  const isStale = plan !== null && planKey !== currentKey;

  const { events, clear } = useSSE(sseEndpoint, {
    // Execution starts only once the progress stream is open, so no event is missed.
    onOpen: () => startPending(),
  });

  const startPending = () => {
    const id = pendingRef.current;
    if (!id) return;
    pendingRef.current = null;
    setIsStarting(false);
    void runExecute(id);
  };

  const handleGeneratePlan = async (refresh = false) => {
    setResult(null);
    setExecError(null);
    try {
      const next = await createPlan.mutateAsync({ refresh });
      setPlan(next);
      setPlanKey(currentKey);
    } catch (error) {
      console.error('Failed to generate plan:', error);
    }
  };

  const runExecute = async (planId: string) => {
    try {
      setResult(await executePlan.mutateAsync(planId));
      setPlan(null);
    } catch (error) {
      setExecError(error instanceof Error ? error.message : 'Execution failed');
    } finally {
      setSseEndpoint(null);
    }
  };

  const handleExecute = () => {
    if (!plan || ui.isDryRun || isStale) return;
    clear();
    setResult(null);
    setExecError(null);
    pendingRef.current = plan.id;
    setIsStarting(true);
    setSseEndpoint('/api/events');
  };

  // A stream that never opens must not leave the execution pending forever.
  useEffect(() => {
    if (!isStarting) return;
    const timer = setTimeout(startPending, 3000);
    return () => clearTimeout(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [isStarting]);

  const isExecuting = executePlan.isPending || isStarting;
  const suggestions = plan?.groupingSuggestions ?? [];
  const activeBuckets = plan?.genreStats.filter((g) => !g.excluded) ?? [];

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-3xl font-bold text-white mb-2">Changes</h1>
          <p className="text-spotify-lightgray">Configure the sort, review the plan, then apply it</p>
        </div>
        <div className="flex gap-2">
          {plan && (
            <Button variant="ghost" onClick={() => handleGeneratePlan(true)} disabled={createPlan.isPending}>
              Re-fetch library
            </Button>
          )}
          <Button onClick={() => handleGeneratePlan()} isLoading={createPlan.isPending}>
            {plan ? 'Refresh Plan' : 'Generate Plan'}
          </Button>
        </div>
      </div>

      {!ui.isDryRun && (
        <Card variant="highlighted" className="border-red-600">
          <CardContent className="flex items-start space-x-3 p-4">
            <AlertTriangle className="w-5 h-5 text-red-500 mt-0.5 flex-shrink-0" />
            <div>
              <h4 className="text-white font-bold mb-1">Live Mode Active</h4>
              <p className="text-sm text-spotify-lightgray">
                Executing will modify your Spotify playlists, including deleting the ones listed below.
                Toggle "Dry Run" in the header to stay in preview.
              </p>
            </div>
          </CardContent>
        </Card>
      )}

      <Card>
        <CardHeader>
          <div className="flex items-center space-x-3">
            <div className="p-2 bg-purple-600 rounded-lg">
              <SlidersHorizontal className="w-5 h-5 text-white" />
            </div>
            <div>
              <CardTitle>Sorting Options</CardTitle>
              <p className="text-sm text-spotify-lightgray mt-1">Every song ends up in exactly one playlist.</p>
            </div>
          </div>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            <NumberField
              label="Maximum playlists"
              hint="Smallest genres fold into their family (e.g. Rock), then into “Other”."
              value={ui.maxPlaylists}
              onChange={ui.setMaxPlaylists}
            />
            <NumberField
              label="Minimum tracks per playlist"
              hint="Genres with fewer tracks are folded the same way."
              value={ui.minTracksPerPlaylist}
              onChange={ui.setMinTracksPerPlaylist}
            />
          </div>
          <div className="flex flex-wrap items-center justify-between gap-4">
            <div className="flex flex-wrap items-center gap-6">
              <Toggle checked={ui.includeLikedSongs} onChange={() => ui.setIncludeLikedSongs(!ui.includeLikedSongs)} label="Include Liked Songs" />
              <Toggle checked={ui.reworkAll} onChange={() => ui.setReworkAll(!ui.reworkAll)} label="Rework all my playlists" />
              <Toggle
                checked={ui.familiesOnly}
                onChange={() => ui.setFamiliesOnly(!ui.familiesOnly)}
                label="Main categories only (Rock, Pop, Electronic…)"
              />
            </div>
            <div className="text-sm text-spotify-lightgray">
              {ui.reworkAll ? (
                <>
                  <Badge variant="danger">All your playlists in rework</Badge>{' '}
                  {ui.keepPlaylistIds.length > 0 ? `${ui.keepPlaylistIds.length} kept. ` : 'None kept. '}
                </>
              ) : ui.reworkPlaylistIds.length > 0 ? (
                <>
                  <Badge variant="warning">{ui.reworkPlaylistIds.length} playlists in rework</Badge>{' '}
                </>
              ) : (
                'No existing playlist in rework. '
              )}
              <Link to="/playlists" className="text-spotify-green hover:underline">
                Choose playlists
              </Link>
            </div>
          </div>
          {isStale && (
            <div className="bg-yellow-900/20 border border-yellow-600 rounded-lg p-3">
              <p className="text-yellow-400 text-sm">Settings changed — click "Refresh Plan" before executing.</p>
            </div>
          )}
        </CardContent>
      </Card>

      {suggestions.length > 0 && !ui.familiesOnly && (
        <Card>
          <CardHeader>
            <div className="flex items-center justify-between">
              <div className="flex items-center space-x-3">
                <div className="p-2 bg-orange-600 rounded-lg">
                  <Layers className="w-5 h-5 text-white" />
                </div>
                <div>
                  <CardTitle>Genre Grouping</CardTitle>
                  <p className="text-sm text-spotify-lightgray mt-1">Always merge a whole family into one playlist</p>
                </div>
              </div>
              <div className="flex gap-2">
                <Button variant="ghost" size="sm" onClick={() => ui.enableAllGroups(suggestions.map((s) => s.parentGenre))}>
                  Enable All
                </Button>
                <Button variant="ghost" size="sm" onClick={ui.disableAllGroups}>
                  Disable All
                </Button>
              </div>
            </div>
          </CardHeader>
          <CardContent className="flex flex-wrap gap-2">
            {suggestions.map((s) => {
              const on = ui.enabledGroups.includes(s.parentGenre);
              return (
                <button
                  key={s.parentGenre}
                  onClick={() => ui.toggleGroup(s.parentGenre)}
                  title={s.childGenres.join(', ')}
                  className={`px-3 py-1.5 rounded-full text-sm font-medium transition-all ${
                    on ? 'bg-spotify-green text-white' : 'bg-spotify-darkgray text-spotify-lightgray hover:text-white'
                  }`}
                >
                  {s.parentGenre} · {s.totalTracks} tracks · {s.playlistsToMerge} sub-genres
                </button>
              );
            })}
          </CardContent>
        </Card>
      )}

      {result && (
        <Card variant="highlighted" className={result.success ? 'border-spotify-green' : 'border-yellow-600'}>
          <CardContent className="p-4 space-y-2">
            <div className="flex items-center gap-2">
              <CheckCircle2 className={`w-5 h-5 ${result.success ? 'text-spotify-green' : 'text-yellow-500'}`} />
              <h4 className="text-white font-bold">
                {result.success ? 'Changes applied' : `Applied with ${result.errors.length} errors`}
              </h4>
            </div>
            <p className="text-sm text-spotify-lightgray">
              {result.playlistsCreated} created · {result.playlistsAdopted} adopted · {result.playlistsUpdated} updated · {result.playlistsDeleted} deleted ·{' '}
              {result.tracksAdded} tracks added · {result.tracksRemoved} removed · {result.duplicatesRemoved} duplicates cleaned
            </p>
            {result.errors.slice(0, 10).map((e, i) => (
              <p key={i} className="text-xs text-red-400 font-mono">
                {e.operation} {e.playlist}: {e.error}
              </p>
            ))}
          </CardContent>
        </Card>
      )}
      {execError && <p className="text-red-500">{execError}</p>}
      {createPlan.error && <p className="text-red-500">{(createPlan.error as Error).message}</p>}

      {!plan && !createPlan.isPending && !result && (
        <Card>
          <CardContent className="p-6">
            <p className="text-spotify-lightgray">Click "Generate Plan" to preview the changes.</p>
          </CardContent>
        </Card>
      )}

      {plan && (
        <>
          <div className="flex items-center justify-between">
            <div className="flex items-center space-x-3">
              <Badge variant={ui.isDryRun ? 'success' : 'danger'}>{ui.isDryRun ? 'Preview Mode' : 'Live Mode'}</Badge>
              <span className="text-sm text-spotify-lightgray">
                Sorting {plan.totalPoolTracks} distinct tracks ({plan.totalLikedTracks} liked)
                {plan.inferredGenreTracks > 0 && ` · ${plan.inferredGenreTracks} genres found via similar artists`}
                {plan.uncategorizedTracks.length > 0 && ` · ${plan.uncategorizedTracks.length} still unknown`}
              </span>
            </div>
            <Button
              onClick={handleExecute}
              disabled={ui.isDryRun || isExecuting || isStale}
              isLoading={isExecuting}
              variant="primary"
              className="gap-2"
            >
              <Play className="w-4 h-4" />
              {isExecuting ? 'Executing...' : 'Execute Changes'}
            </Button>
          </div>

          <ChangeSummary
            targetPlaylists={activeBuckets.length}
            tracksToAdd={plan.tracksToAdd.length}
            tracksToRemove={plan.tracksToRemove.length}
            duplicates={plan.duplicatesToCollapse.length}
            playlistsToCreate={plan.playlistsToCreate.length}
            playlistsToDelete={plan.playlistsToDelete.length}
          />

          <Card>
            <CardHeader>
              <div className="flex items-center justify-between">
                <div className="flex items-center space-x-3">
                  <div className="p-2 bg-blue-600 rounded-lg">
                    <ListMusic className="w-5 h-5 text-white" />
                  </div>
                  <div>
                    <CardTitle>Resulting Playlists</CardTitle>
                    <p className="text-sm text-spotify-lightgray mt-1">
                      Click to skip a playlist: its songs stay where they are. Refresh the plan to apply.
                    </p>
                  </div>
                </div>
                <Button variant="ghost" size="sm" onClick={ui.enableAllPlaylists}>
                  Enable All
                </Button>
              </div>
            </CardHeader>
            <CardContent className="flex flex-wrap gap-2">
              {plan.genreStats.map((g) => {
                const skipped = ui.disabledPlaylists.includes(g.genre);
                return (
                  <button
                    key={g.genre}
                    onClick={() => ui.togglePlaylist(g.genre)}
                    title={g.mergedGenres.join(', ')}
                    className={`inline-flex items-center gap-2 px-3 py-1.5 rounded-full text-sm font-medium transition-all ${
                      skipped
                        ? 'bg-spotify-darkgray text-spotify-lightgray/50 line-through'
                        : g.isNew
                          ? 'bg-blue-600 text-white hover:bg-blue-500'
                          : 'bg-spotify-gray text-white hover:bg-spotify-gray/80'
                    }`}
                  >
                    {g.playlistName && g.playlistName !== g.genre ? `${g.genre} → ${g.playlistName}` : g.genre}
                    <span className="opacity-70">{g.trackCount}</span>
                    {g.isNew && !skipped && <span className="text-xs opacity-80">new</span>}
                  </button>
                );
              })}
            </CardContent>
          </Card>

          {(plan.playlistsToAdopt.length > 0 || plan.playlistsToDelete.length > 0 || plan.playlistsToUpdate.length > 0) && (
            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              {plan.playlistsToUpdate.length > 0 && (
                <Card>
                  <CardHeader>
                    <div className="flex items-center gap-2">
                      <Pencil className="w-5 h-5 text-blue-400" />
                      <CardTitle>Kept playlists to update</CardTitle>
                    </div>
                  </CardHeader>
                  <CardContent className="space-y-2 text-sm">
                    {plan.playlistsToUpdate.map((u) => (
                      <div key={u.playlistId}>
                        <p className="text-white">
                          {u.playlistName}
                          {u.name && <span className="text-spotify-lightgray"> → renamed “{u.name}”</span>}
                        </p>
                        {u.description && <p className="text-xs text-spotify-lightgray truncate">Description: {u.description}</p>}
                      </div>
                    ))}
                  </CardContent>
                </Card>
              )}
              {plan.playlistsToAdopt.length > 0 && (
                <Card>
                  <CardHeader>
                    <div className="flex items-center gap-2">
                      <Recycle className="w-5 h-5 text-spotify-green" />
                      <CardTitle>Playlists kept as genre playlists</CardTitle>
                    </div>
                  </CardHeader>
                  <CardContent className="space-y-1 text-sm">
                    {plan.playlistsToAdopt.map((a) => (
                      <p key={a.playlistId} className="text-white">
                        {a.playlistName} <span className="text-spotify-lightgray">→ {a.bucket}</span>
                      </p>
                    ))}
                  </CardContent>
                </Card>
              )}
              {plan.playlistsToDelete.length > 0 && (
                <Card>
                  <CardHeader>
                    <div className="flex items-center gap-2">
                      <Trash2 className="w-5 h-5 text-red-500" />
                      <CardTitle>Playlists to delete</CardTitle>
                    </div>
                  </CardHeader>
                  <CardContent className="space-y-1 text-sm">
                    {plan.playlistsToDelete.map((d) => (
                      <p key={d.id} className="text-white">
                        {d.name} <span className="text-spotify-lightgray">— {d.reason}</span>
                      </p>
                    ))}
                  </CardContent>
                </Card>
              )}
            </div>
          )}

          <ChangeDiff
            tracksToAdd={plan.tracksToAdd}
            tracksToRemove={plan.tracksToRemove}
            duplicatesToCollapse={plan.duplicatesToCollapse}
          />
        </>
      )}

      {events.length > 0 && <LiveLog events={events} />}
    </div>
  );
}
