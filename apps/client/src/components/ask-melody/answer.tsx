import { defineCatalog } from '@json-render/core';
import { defineRegistry, JSONUIProvider, Renderer } from '@json-render/react';
import { schema } from '@json-render/react/schema';
import { Check, Palette } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { z } from 'zod';
import { Choices } from '@/components/profile/preferences';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { modes, skins } from '@/lib/preferences';
import { cn } from '@/lib/utils';
import { usePreferences } from '@/providers/PreferencesProvider';
import { AppAction, appActionProps } from './app-action';
import { ExternalSearch } from './external-search';
import { LibraryAction, libraryActionProps } from './library-action';
import { ListeningSummary } from './listening-summary';
import { MusicResults } from './music-results';
import { PlayerAction } from './player-action';
import { Playlist } from './playlist';
import { type Answer, albumProps, artistProps, externalSearchProps, playerProps, playlistProps, statsProps, textProps, themeProps, trackProps } from './response';

const catalog = defineCatalog(schema, {
  components: {
    Reply: { props: z.object({}), slots: ['default'], description: 'Ordered reply' },
    Text: { props: textProps, description: 'Plain text' },
    Artists: { props: artistProps, description: 'Discover or find artists' },
    Albums: { props: albumProps, description: 'Discover or find albums' },
    Tracks: { props: trackProps, description: 'Find tracks in the library' },
    ExternalSearch: { props: externalSearchProps, description: 'Search connected music sources' },
    Stats: { props: statsProps, description: 'Local listening insights' },
    Theme: { props: themeProps, description: 'Choose or apply a theme' },
    Player: { props: playerProps, description: 'Propose a player action' },
    LibraryAction: { props: libraryActionProps, description: 'Propose an action on music in the library' },
    AppAction: { props: appActionProps, description: 'Open a Melody Manager control or change a preference' },
    Playlist: { props: playlistProps, description: 'A selection from the listener’s library' },
  },
  actions: {},
});

export function MessageBubble({ user = false, children }: { user?: boolean; children: string }) {
  return <p className={cn('w-fit max-w-[90%] rounded-2xl px-4 py-2 text-sm leading-relaxed whitespace-pre-wrap wrap-anywhere', user ? 'ml-auto rounded-br-sm bg-primary/10' : 'mr-auto rounded-bl-sm bg-muted')}>{children}</p>;
}

function ThemeAction(proposal: z.infer<typeof themeProps>) {
  const { t } = useTranslation();
  const {
    preferences: { appearance },
    update,
  } = usePreferences();
  const { theme, mode, accent } = proposal;
  if (!theme && !mode && !accent) {
    return (
      <Card className="gap-0 divide-y py-0">
        <Choices label={t('AskMelody.theme')} options={skins} value={appearance.theme} onChange={(theme) => update({ appearance: { theme } })} render={(id) => t(`Appearance.names.${id}`)} />
        <Choices label={t('Appearance.mode')} options={modes} value={appearance.mode} onChange={(mode) => update({ appearance: { mode } })} render={(id) => t(`Appearance.${id}`)} />
      </Card>
    );
  }
  const active = (!theme || theme === appearance.theme) && (!mode || mode === appearance.mode) && (!accent || accent === appearance.accent);
  const label = [theme && t(`Appearance.names.${theme}`), mode && t(`Appearance.${mode}`), accent && t(`Appearance.accents.${accent}`)].filter(Boolean).join(' · ');
  return (
    <Button size="sm" variant={active ? 'outline' : 'default'} className="h-auto min-h-8 max-w-full whitespace-normal" disabled={active} onClick={() => update({ appearance: proposal })}>
      {active ? <Check /> : <Palette />}
      {t(active ? 'AskMelody.activeTheme' : 'AskMelody.applyTheme', { label })}
    </Button>
  );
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
    Theme: ({ props }) => <ThemeAction {...props} />,
    Player: ({ props }) => <PlayerAction {...props} />,
    LibraryAction: ({ props }) => <LibraryAction {...props} />,
    AppAction: ({ props }) => <AppAction {...props} />,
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
