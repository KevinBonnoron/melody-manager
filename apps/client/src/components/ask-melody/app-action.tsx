import { Link } from '@tanstack/react-router';
import { ArrowRight, Check, ChevronDown, Globe2, Headphones, History, Library, Loader2, LogOut, type LucideIcon, Palette, PanelLeft, Plug, Search, Share2, ShieldCheck, SlidersHorizontal, Speaker, UserRound, Users } from 'lucide-react';
import { type ReactNode, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { z } from 'zod';
import { AdminUsers } from '@/components/admin/admin-users';
import { SourceFilterBar } from '@/components/atoms/source-filter-bar';
import { TaskNotifications } from '@/components/atoms/task-notifications';
import { DevicesPage } from '@/components/devices/devices-page';
import { HistoryPage } from '@/components/history/history-page';
import { ChangeServerFallbackDialog, ChangeServerMenuItem } from '@/components/layout/change-server-menu-item';
import { PageHeaderProvider } from '@/components/layout/page-header';
import { SignOutDropdownMenuItem } from '@/components/layout/sign-out-dropdown-menu-item';
import { AccountSettings, SecuritySettings } from '@/components/profile/account-settings';
import { AppearanceSettings } from '@/components/profile/appearance-settings';
import { useLoudnessSettings } from '@/components/profile/playback-settings';
import { LibrarySettings, PlaybackSettings, RegionSettings } from '@/components/profile/preferences';
import { getProviderInfoFromManifests } from '@/components/providers/provider-info';
import { ProviderMark } from '@/components/providers/provider-mark';
import { SharesPage } from '@/components/shares/shares-page';
import { SourcesPage } from '@/components/sources/sources-page';
import { Button, buttonVariants } from '@/components/ui/button';
import { DialogClose, DialogPageContext } from '@/components/ui/dialog';
import { DropdownMenu, DropdownMenuContent, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';
import { useSidebar } from '@/components/ui/sidebar';
import { useActiveSources } from '@/hooks/use-active-sources';
import { useAuthUser } from '@/hooks/use-auth-user';
import { openCommandDialog } from '@/hooks/use-command-dialog';
import { usePlugins } from '@/hooks/use-plugins';
import { LANGUAGES } from '@/i18n';
import { LOUDNESS_TARGETS } from '@/lib/loudness';
import { coverSizes, dateFormats, densities, libraryTabs, progressShapes, waveStyles } from '@/lib/preferences';
import { usePreferences } from '@/providers/PreferencesProvider';
import { type LibraryTab, useTheme } from '@/providers/ThemeProvider';

const pages = {
  home: ['/', 'AppSidebar.home'],
  library: ['/library', 'AppSidebar.library'],
  search: ['/search', 'AppSidebar.search'],
  history: ['/history', 'HistoryPage.title'],
  stats: ['/stats', 'StatsPage.title'],
  encore: ['/encore', 'Encore.brand'],
  profile: ['/profile', 'ProfilePage.title'],
  shares: ['/shares', 'SharesPage.title'],
  sources: ['/sources', 'SourcesPage.title'],
  devices: ['/devices', 'DevicesPage.title'],
  adminUsers: ['/admin/users', 'Admin.usersTitle'],
  adminSettings: ['/admin/settings', 'AdminSettings.title'],
} as const;

const panels = {
  account: ['ProfilePage.sections.account', UserRound, AccountSettings],
  security: ['ProfilePage.sections.security', ShieldCheck, SecuritySettings],
  appearance: ['ProfilePage.sections.appearance', Palette, AppearanceSettings],
  playback: ['ProfilePage.sections.playback', Headphones, PlaybackSettings],
  region: ['ProfilePage.sections.region', Globe2, RegionSettings],
  librarySettings: ['AppAction.librarySettings', Library, LibrarySettings],
  shares: ['SharesPage.title', Share2, SharesPage],
  sources: ['SourcesPage.title', Plug, SourcesPage],
  devices: ['DevicesPage.title', Speaker, DevicesPage],
  adminUsers: ['Admin.usersTitle', Users, AdminUsers],
} as const;

const periods = { all: 'allPeriods', today: 'today', week: '7days', month: '30days' } as const;
const sourceTabs = ['all', 'artists', 'albums', 'tracks'] as const;
const loudnessTargets = Object.fromEntries(LOUDNESS_TARGETS.map(({ id, lufs }) => [id, lufs]));

export const appActionProps = z.discriminatedUnion('action', [
  z.strictObject({ action: z.enum(Object.keys(panels) as (keyof typeof panels)[]) }),
  z.strictObject({ action: z.enum(['tasks', 'quickSearch', 'toggleSidebar', 'signOut']) }),
  z.strictObject({ action: z.literal('open'), page: z.enum(Object.keys(pages) as (keyof typeof pages)[]) }),
  z.strictObject({ action: z.literal('library'), tab: z.enum(libraryTabs) }),
  z.strictObject({ action: z.literal('source'), tab: z.enum(sourceTabs) }),
  z.strictObject({ action: z.literal('history'), period: z.enum(Object.keys(periods) as (keyof typeof periods)[]) }),
  z.strictObject({ action: z.literal('encore'), year: z.int().min(1971).max(9999) }),
  z.strictObject({ action: z.literal('defaultTab'), value: z.enum(libraryTabs) }),
  z.strictObject({ action: z.literal('coverSize'), value: z.enum(coverSizes) }),
  z.strictObject({ action: z.literal('density'), value: z.enum(densities) }),
  z.strictObject({ action: z.literal('language'), value: z.enum(['browser', ...LANGUAGES]) }),
  z.strictObject({ action: z.literal('dateFormat'), value: z.enum(dateFormats) }),
  z.strictObject({ action: z.literal('progressShape'), value: z.enum(['auto', ...progressShapes]) }),
  z.strictObject({ action: z.literal('waveStyle'), value: z.enum(waveStyles) }),
  z.strictObject({ action: z.literal('loudnessTarget'), value: z.enum(LOUDNESS_TARGETS.map(({ id }) => id)) }),
  z.strictObject({ action: z.enum(['showMetadata', 'progressCursor', 'normalizeLoudness']), value: z.boolean() }),
]);

type Props = z.infer<typeof appActionProps>;
const linkClass = buttonVariants({ size: 'sm', variant: 'outline', className: 'h-auto min-h-8 max-w-full whitespace-normal wrap-anywhere' });

function Panel({ label, icon: Icon, children }: { label: string; icon: LucideIcon; children: ReactNode }) {
  const [open, setOpen] = useState(false);
  return (
    <div className="min-w-0 space-y-3">
      <Button size="sm" variant="outline" aria-expanded={open} onClick={() => setOpen(!open)}>
        <Icon />
        {label}
        <ChevronDown className={open ? 'rotate-180' : undefined} />
      </Button>
      {open && (
        <DialogPageContext value>
          <PageHeaderProvider>
            <div className="min-w-0 overflow-x-auto">{children}</div>
          </PageHeaderProvider>
        </DialogPageContext>
      )}
    </div>
  );
}

function PreferenceAction({ action, value }: Extract<Props, { value: unknown }>) {
  const { t } = useTranslation();
  const { preferences, update } = usePreferences();
  const { progressShape } = useTheme();
  const loudness = useLoudnessSettings();
  const { appearance, library, playback, regional } = preferences;

  function proposal(label: string, choice: string, selected: boolean, apply: () => void, reason?: string, saving = false) {
    return (
      <div className="space-y-2">
        <Button size="sm" variant={selected ? 'outline' : 'default'} className="h-auto min-h-8 max-w-full whitespace-normal wrap-anywhere" disabled={selected || saving || !!reason} aria-pressed={selected} aria-busy={saving} onClick={apply}>
          {saving ? <Loader2 className="animate-spin" /> : selected ? <Check /> : <SlidersHorizontal />}
          {label} · {choice}
        </Button>
        {reason && (
          <>
            <p className="text-xs text-muted-foreground">{reason}</p>
            <Panel label={t('ProfilePage.sections.playback')} icon={Headphones}>
              <PlaybackSettings />
            </Panel>
          </>
        )}
      </div>
    );
  }

  switch (action) {
    case 'density':
      return proposal(t('Appearance.density'), t(`Appearance.${value}`), appearance.density === value, () => update({ appearance: { density: value } }));
    case 'language':
      return proposal(t('Appearance.language'), t(`Appearance.languages.${value}`), regional.language === value, () => update({ regional: { language: value } }));
    case 'dateFormat': {
      const sample = value === 'auto' ? t('Appearance.automatic') : { dmy: '31/12/2026', mdy: '12/31/2026', iso: '2026-12-31' }[value];
      return proposal(t('Appearance.dateFormat'), sample, regional.dateFormat === value, () => update({ regional: { dateFormat: value } }));
    }
    case 'defaultTab':
      return proposal(t('Appearance.defaultTab'), t(`LibraryPage.${value === 'all' ? 'tabAll' : value}`), library.defaultTab === value, () => update({ library: { defaultTab: value } }));
    case 'coverSize':
      return proposal(t('Appearance.coverSize'), t(`Appearance.${value}`), library.coverSize === value, () => update({ library: { coverSize: value } }));
    case 'showMetadata':
      return proposal(t('Appearance.metadata'), t(value ? 'DevicesPage.on' : 'DevicesPage.off'), library.showMetadata === value, () => update({ library: { showMetadata: value } }));
    case 'progressShape':
      return proposal(t('Appearance.progress'), t(value === 'auto' ? 'Appearance.auto' : `Appearance.progressShapes.${value}`), playback.progressShape === value, () => update({ playback: { progressShape: value } }));
    case 'progressCursor':
      return proposal(t('Appearance.progressCursor'), t(value ? 'DevicesPage.on' : 'DevicesPage.off'), (progressShape !== 'plain' && playback.progressCursor) === value, () => update({ playback: { progressCursor: value } }), progressShape === 'plain' ? t('Appearance.progressCursorPlain') : undefined);
    case 'waveStyle':
      return proposal(t('Appearance.waveStyle'), t(`Appearance.waveStyles.${value}`), playback.waveStyle === value, () => update({ playback: { waveStyle: value } }), progressShape !== 'wave' ? t('AppAction.waveRequired') : undefined);
    case 'normalizeLoudness':
      return proposal(t('Playback.normalize'), t(value ? 'DevicesPage.on' : 'DevicesPage.off'), loudness.enabled === value, () => loudness.save({ normalizeLoudness: value }), undefined, loudness.saving);
    case 'loudnessTarget': {
      const lufs = loudnessTargets[value];
      return proposal(t('Playback.target'), `${t(`Playback.targets.${value}`)} · ${lufs} LUFS`, loudness.target === lufs, () => loudness.save({ loudnessTarget: lufs }), !loudness.enabled ? t('AppAction.normalizeRequired') : undefined, loudness.saving);
    }
  }
}

function LibraryLink({ tab }: { tab: LibraryTab }) {
  const { t } = useTranslation();
  const [source, setSource] = useState('all');
  return (
    <div className="space-y-2">
      {tab !== 'playlists' && <SourceFilterBar value={source} onChange={setSource} />}
      <DialogClose asChild>
        <Link to="/library" search={{ tab, source: source === 'all' ? undefined : source }} className={linkClass}>
          <Library />
          {t('AppSidebar.library')} · {t(`LibraryPage.${tab === 'all' ? 'tabAll' : tab}`)}
          <ArrowRight />
        </Link>
      </DialogClose>
    </div>
  );
}

function SourceLinks({ tab }: { tab: (typeof sourceTabs)[number] }) {
  const { t } = useTranslation();
  const { active } = useActiveSources();
  const { manifests } = usePlugins();
  const info = getProviderInfoFromManifests(t, manifests);
  if (!active.length) {
    return (
      <Panel label={t('SourcesPage.title')} icon={Plug}>
        <SourcesPage />
      </Panel>
    );
  }
  return (
    <div className="flex flex-wrap gap-2">
      {active.map(({ id, type }) => (
        <DialogClose key={id} asChild>
          <Link to="/sources/$type" params={{ type }} search={{ tab }} className={linkClass}>
            <ProviderMark provider={type} size="xs" />
            {info[type]?.title ?? type} · {t(`LibraryPage.${tab === 'all' ? 'tabAll' : tab}`)}
            <ArrowRight />
          </Link>
        </DialogClose>
      ))}
    </div>
  );
}

function SessionMenu() {
  const { t } = useTranslation();
  const [failed, setFailed] = useState(false);
  return (
    <>
      <DropdownMenu modal>
        <DropdownMenuTrigger asChild>
          <Button size="sm" variant="outline">
            <LogOut />
            {t('SignOutDropdownMenuItem.label')}
            <ChevronDown />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="z-[250]">
          <ChangeServerMenuItem onRevocationFailed={() => setFailed(true)} />
          <SignOutDropdownMenuItem />
        </DropdownMenuContent>
      </DropdownMenu>
      <ChangeServerFallbackDialog open={failed} onOpenChange={setFailed} />
    </>
  );
}

export function AppAction(props: Props) {
  const { t } = useTranslation();
  const { role } = useAuthUser();
  const { toggleSidebar } = useSidebar();
  if (role !== 'admin' && (props.action === 'adminUsers' || (props.action === 'open' && (props.page === 'adminUsers' || props.page === 'adminSettings')))) {
    return <p className="text-sm text-muted-foreground">{t('AppAction.unavailable')}</p>;
  }
  if ('value' in props) {
    return <PreferenceAction {...props} />;
  }
  switch (props.action) {
    case 'open': {
      const [to, label] = pages[props.page];
      return (
        <DialogClose asChild>
          <Link to={to} className={linkClass}>
            {t(label)} <ArrowRight />
          </Link>
        </DialogClose>
      );
    }
    case 'library':
      return <LibraryLink tab={props.tab} />;
    case 'source':
      return <SourceLinks tab={props.tab} />;
    case 'history':
      return (
        <Panel label={`${t('HistoryPage.title')} · ${t(`HistoryPage.${periods[props.period]}`)}`} icon={History}>
          <HistoryPage initialPeriod={props.period} />
        </Panel>
      );
    case 'encore':
      return (
        <DialogClose asChild>
          <Link to="/encore" search={{ year: props.year }} className={linkClass}>
            {t('Encore.title', { year: props.year })} <ArrowRight />
          </Link>
        </DialogClose>
      );
    case 'tasks':
      return <TaskNotifications showLabel />;
    case 'signOut':
      return <SessionMenu />;
    case 'quickSearch':
      return (
        <Button size="sm" variant="outline" onClick={() => openCommandDialog('k')}>
          <Search />
          {t('AppSidebar.search')}
        </Button>
      );
    case 'toggleSidebar':
      return (
        <DialogClose asChild>
          <Button size="sm" variant="outline" onClick={toggleSidebar}>
            <PanelLeft />
            {t('AppSidebar.toggle')}
          </Button>
        </DialogClose>
      );
    default: {
      const [key, icon, Content] = panels[props.action];
      return (
        <Panel label={t(key)} icon={icon}>
          <Content />
        </Panel>
      );
    }
  }
}
