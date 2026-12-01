import { useState } from 'react';
import type { TrackMove as TrackMoveType } from '@/lib/types';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/Card';
import { TrackMove } from './TrackMove';
import { Button } from '@/components/ui/Button';

const PAGE = 100;

interface MoveListProps {
  title: string;
  titleClass: string;
  moves: TrackMoveType[];
  variant: 'add' | 'remove' | 'duplicate';
}

function MoveList({ title, titleClass, moves, variant }: MoveListProps) {
  const [open, setOpen] = useState(true);
  const [limit, setLimit] = useState(PAGE);
  if (moves.length === 0) return null;

  return (
    <Card>
      <CardHeader>
        <div className="flex items-center justify-between">
          <CardTitle className={titleClass}>
            {title} ({moves.length})
          </CardTitle>
          <Button variant="ghost" size="sm" onClick={() => setOpen(!open)}>
            {open ? 'Hide' : 'Show'}
          </Button>
        </div>
      </CardHeader>
      {open && (
        <CardContent className="space-y-3">
          {/* Rendering thousands of cards freezes the page, so the list is paged. */}
          {moves.slice(0, limit).map((move) => (
            <TrackMove key={`${move.trackId}-${move.fromPlaylist}-${move.toPlaylist}`} move={move} variant={variant} />
          ))}
          {moves.length > limit && (
            <Button variant="ghost" size="sm" onClick={() => setLimit(limit + PAGE)}>
              Show {Math.min(PAGE, moves.length - limit)} more of {moves.length - limit} remaining
            </Button>
          )}
        </CardContent>
      )}
    </Card>
  );
}

interface ChangeDiffProps {
  tracksToAdd: TrackMoveType[];
  tracksToRemove: TrackMoveType[];
  duplicatesToCollapse: TrackMoveType[];
}

export function ChangeDiff({ tracksToAdd, tracksToRemove, duplicatesToCollapse }: ChangeDiffProps) {
  return (
    <div className="space-y-6">
      <MoveList title="Tracks to Add" titleClass="text-green-500" moves={tracksToAdd} variant="add" />
      <MoveList title="Tracks to Remove" titleClass="text-red-500" moves={tracksToRemove} variant="remove" />
      <MoveList
        title="Duplicates to Clean"
        titleClass="text-yellow-500"
        moves={duplicatesToCollapse}
        variant="duplicate"
      />
    </div>
  );
}
