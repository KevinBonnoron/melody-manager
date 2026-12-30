import { Link, useLocation } from '@tanstack/react-router';
import { SlidersHorizontal, Speaker } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { SidebarGroup, SidebarGroupLabel, SidebarMenu, SidebarMenuButton, SidebarMenuItem } from '@/components/ui/sidebar';
import { useAuthUser } from '@/hooks/use-auth-user';
import { useDeviceProviders } from '@/hooks/use-device-providers';
import { useDevices } from '@/hooks/use-devices';
import { usePlugins } from '@/hooks/use-plugins';
import { useUndecidedSpeakers } from '@/hooks/use-speakers';
import { cn } from '@/lib/utils';
import type { Provider } from '@/shared';
import { SpeakerAddressesSheet } from '../devices/speaker-addresses-sheet';
import { getProviderInfoFromManifests, type ProviderIcon } from '../providers/provider-info';

export function SidebarDevices() {
  const { t } = useTranslation();
  const { pathname } = useLocation();
  const { manifests } = usePlugins();
  const deviceProviders = useDeviceProviders();
  const { speakers } = useDevices();
  const user = useAuthUser();
  const undecided = useUndecidedSpeakers();
  const [configuring, setConfiguring] = useState<string | null>(null);
  const configured = deviceProviders.find((p) => p.type === configuring);
  const providerInfo = useMemo(() => getProviderInfoFromManifests(t, manifests), [t, manifests]);
  const on = useMemo(() => deviceProviders.filter((p) => p.enabled), [deviceProviders]);
  const off = useMemo(() => deviceProviders.filter((p) => !p.enabled), [deviceProviders]);

  const isAdmin = user.role === 'admin';
  const waiting = isAdmin ? undecided.length : 0;

  if (deviceProviders.length === 0) {
    return null;
  }

  return (
    <SidebarGroup>
      <SidebarGroupLabel className="justify-between">
        <span>{t('AppSidebar.devices')}</span>
        <span className="text-[10px] text-muted-foreground/60 font-normal">{t('AppSidebar.devicesFound', { count: speakers.length })}</span>
      </SidebarGroupLabel>
      <SidebarMenu>
        <SidebarMenuItem>
          <SidebarMenuButton asChild tooltip={waiting > 0 ? t('DevicesPage.undecided', { count: waiting }) : t('AppSidebar.allDevices')} isActive={pathname === '/devices'}>
            <Link to="/devices">
              <Speaker className="h-[18px] w-[18px] shrink-0" />
              <span className="flex-1">{t('AppSidebar.allDevices')}</span>
              {waiting > 0 && <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-primary shadow-[0_0_6px_var(--primary)]" />}
              <span className="text-[10px] tabular-nums text-muted-foreground font-mono">{speakers.length}</span>
            </Link>
          </SidebarMenuButton>
        </SidebarMenuItem>

        {on.map((provider) => (
          <DeviceItem key={provider.id} provider={provider} title={providerInfo[provider.type]?.title ?? provider.type} icon={providerInfo[provider.type]?.icon ?? Speaker} found={speakers.filter((s) => s.type === provider.type).length} active={pathname === `/devices/${provider.type}`} />
        ))}

        {isAdmin && off.length > 0 && <div className="mx-2 my-1 h-px bg-border" />}
        {isAdmin && off.map((provider) => <OffDeviceItem key={provider.id} title={providerInfo[provider.type]?.title ?? provider.type} icon={providerInfo[provider.type]?.icon ?? Speaker} onConfigure={() => setConfiguring(provider.type)} />)}
      </SidebarMenu>
      {isAdmin && configured && <SpeakerAddressesSheet provider={configured} title={providerInfo[configured.type]?.title ?? configured.type} onClose={() => setConfiguring(null)} />}
    </SidebarGroup>
  );
}

function DeviceItem({ provider, title, icon: Icon, found, active, muted = false }: { provider: Provider; title: string; icon: ProviderIcon; found: number; active: boolean; muted?: boolean }) {
  return (
    <SidebarMenuItem>
      <SidebarMenuButton asChild tooltip={title} isActive={active} className={cn(muted && 'text-muted-foreground')}>
        <Link to="/devices/$type" params={{ type: provider.type }}>
          <div className={cn('flex items-center justify-center w-[18px] h-[18px] shrink-0 rounded-[6px] border border-current', muted && 'opacity-40')}>
            <Icon className="h-2.5 w-2.5" />
          </div>
          <span className={cn('flex-1', muted && 'opacity-60')}>{title}</span>
          {!muted && <span className="text-[10px] tabular-nums text-muted-foreground font-mono">{found}</span>}
        </Link>
      </SidebarMenuButton>
    </SidebarMenuItem>
  );
}

function OffDeviceItem({ title, icon: Icon, onConfigure }: { title: string; icon: ProviderIcon; onConfigure: () => void }) {
  const { t } = useTranslation();

  return (
    <SidebarMenuItem>
      <SidebarMenuButton tooltip={t('DevicesPage.settings', { title })} className="text-muted-foreground" onClick={onConfigure}>
        <div className="flex items-center justify-center w-[18px] h-[18px] shrink-0 rounded-[6px] border border-current opacity-40">
          <Icon className="h-2.5 w-2.5" />
        </div>
        <span className="flex-1 opacity-60">{title}</span>
        <SlidersHorizontal className="h-3.5 w-3.5 shrink-0 text-foreground opacity-0 transition-opacity group-hover/menu-item:opacity-100 group-focus-within/menu-item:opacity-100" />
      </SidebarMenuButton>
    </SidebarMenuItem>
  );
}
