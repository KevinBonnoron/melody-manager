import { defineCatalog } from '@json-render/core';
import { defineRegistry, JSONUIProvider, Renderer } from '@json-render/react';
import { schema } from '@json-render/react/schema';
import { z } from 'zod';
import { cn } from '@/lib/utils';
import { ExternalSearch } from './external-search';
import { ListeningSummary } from './listening-summary';
import { MusicResults } from './music-results';
import { Playlist } from './playlist';
import { type Answer, albumProps, artistProps, externalSearchProps, playlistProps, statsProps, textProps, trackProps } from './response';

const catalog = defineCatalog(schema, {
  components: {
    Reply: { props: z.object({}), slots: ['default'], description: 'Ordered reply' },
    Text: { props: textProps, description: 'Plain text' },
    Artists: { props: artistProps, description: 'Discover or find artists' },
    Albums: { props: albumProps, description: 'Discover or find albums' },
    Tracks: { props: trackProps, description: 'Find tracks in the library' },
    ExternalSearch: { props: externalSearchProps, description: 'Search connected music sources' },
    Stats: { props: statsProps, description: 'Local listening insights' },
    Playlist: { props: playlistProps, description: 'A selection from the listener’s library' },
  },
  actions: {},
});

export function MessageBubble({ user = false, children }: { user?: boolean; children: string }) {
  return <p className={cn('w-fit max-w-[90%] rounded-2xl px-4 py-2 text-sm leading-relaxed whitespace-pre-wrap wrap-anywhere', user ? 'ml-auto rounded-br-sm bg-primary/10' : 'mr-auto rounded-bl-sm bg-muted')}>{children}</p>;
}

const { registry } = defineRegistry(catalog, {
  components: {
    Reply: ({ children }) => <div className="space-y-3">{children}</div>,
    Text: ({ props }) => <MessageBubble>{props.text}</MessageBubble>,
    Artists: ({ props }) => <MusicResults kind="artist" {...props} />,
    Albums: ({ props }) => <MusicResults kind="album" {...props} />,
    Tracks: ({ props }) => <MusicResults kind="track" {...props} />,
    ExternalSearch: ({ props }) => <ExternalSearch {...props} />,
    Stats: ({ props }) => <ListeningSummary {...props} />,
    Playlist: ({ props }) => <Playlist {...props} />,
  },
});

export function MelodyAnswer({ blocks }: Answer) {
  const spec = {
    root: 'reply',
    elements: {
      reply: { type: 'Reply', props: {}, children: blocks.map((_, index) => String(index)) },
      ...Object.fromEntries(blocks.entries()),
    },
  };
  return (
    <JSONUIProvider registry={registry}>
      <Renderer spec={spec} registry={registry} />
    </JSONUIProvider>
  );
}
