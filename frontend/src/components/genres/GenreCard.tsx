import { Music2, Sparkles } from 'lucide-react';
import type { GenreStat } from '@/lib/types';
import { Card, CardContent } from '@/components/ui/Card';
import { Badge } from '@/components/ui/Badge';

interface GenreCardProps {
  genre: GenreStat;
}

export function GenreCard({ genre }: GenreCardProps) {
  const merged = genre.mergedGenres?.filter((g) => g !== genre.genre) ?? [];
  return (
    <Card variant={genre.isNew ? 'highlighted' : 'default'}>
      <CardContent className="p-6">
        <div className="flex items-start justify-between mb-2">
          <div className="flex items-center space-x-3 min-w-0">
            <div className="p-3 bg-spotify-green rounded-lg">
              <Music2 className="w-6 h-6 text-white" />
            </div>
            <div className="min-w-0">
              <h3 className="text-lg font-bold text-white truncate">{genre.genre}</h3>
              <p className="text-spotify-lightgray text-sm">
                {genre.trackCount} {genre.trackCount === 1 ? 'track' : 'tracks'}
                {genre.playlistName && genre.playlistName !== genre.genre && ` · in "${genre.playlistName}"`}
              </p>
            </div>
          </div>
          {genre.excluded ? (
            <Badge variant="default">Skipped</Badge>
          ) : (
            genre.isNew && (
              <Badge variant="warning" className="flex items-center gap-1">
                <Sparkles className="w-3 h-3" />
                New
              </Badge>
            )
          )}
        </div>
        {merged.length > 0 && (
          <p className="text-xs text-spotify-lightgray mt-2 line-clamp-2" title={merged.join(', ')}>
            Includes {merged.slice(0, 6).join(', ')}
            {merged.length > 6 && ` +${merged.length - 6} more`}
          </p>
        )}
      </CardContent>
    </Card>
  );
}
