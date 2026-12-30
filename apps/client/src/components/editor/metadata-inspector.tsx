import { AlbumInspector } from './album-inspector';
import { ArtistInspector } from './artist-inspector';
import { useInspectorState } from './inspector-store';
import { TrackInspector } from './track-inspector';

export function MetadataInspector() {
  const { target } = useInspectorState();
  if (!target) {
    return null;
  }
  const { kind, session, ids, draft } = target;
  switch (kind) {
    case 'album':
      return <AlbumInspector key={session} ids={ids} initial={draft} />;
    case 'artist':
      return <ArtistInspector key={session} id={ids[0]} initial={draft} />;
    case 'track':
      return <TrackInspector key={session} ids={ids} initial={draft} />;
  }
}
