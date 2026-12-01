import { Plus, Minus, FolderPlus, FolderMinus, Copy, ListMusic } from 'lucide-react';
import type { LucideIcon } from 'lucide-react';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/Card';

interface ChangeSummaryProps {
  targetPlaylists: number;
  tracksToAdd: number;
  tracksToRemove: number;
  duplicates: number;
  playlistsToCreate: number;
  playlistsToDelete: number;
}

function Stat({ icon: Icon, color, label, value }: { icon: LucideIcon; color: string; label: string; value: number }) {
  return (
    <Card variant="highlighted">
      <CardHeader>
        <div className="flex items-center space-x-3">
          <div className={`p-2 rounded-lg ${color}`}>
            <Icon className="w-5 h-5 text-white" />
          </div>
          <CardTitle>{label}</CardTitle>
        </div>
      </CardHeader>
      <CardContent>
        <p className="text-3xl font-bold text-white">{value}</p>
      </CardContent>
    </Card>
  );
}

export function ChangeSummary(props: ChangeSummaryProps) {
  return (
    <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
      <Stat icon={ListMusic} color="bg-spotify-green" label="Resulting Playlists" value={props.targetPlaylists} />
      <Stat icon={Plus} color="bg-green-600" label="Tracks to Add" value={props.tracksToAdd} />
      <Stat icon={Minus} color="bg-red-600" label="Tracks to Remove" value={props.tracksToRemove} />
      <Stat icon={Copy} color="bg-yellow-600" label="Duplicates to Clean" value={props.duplicates} />
      <Stat icon={FolderPlus} color="bg-blue-600" label="Playlists to Create" value={props.playlistsToCreate} />
      <Stat icon={FolderMinus} color="bg-red-800" label="Playlists to Delete" value={props.playlistsToDelete} />
    </div>
  );
}
