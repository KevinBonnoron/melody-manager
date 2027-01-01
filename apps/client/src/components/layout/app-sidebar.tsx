import { Link } from '@tanstack/react-router';
import { Activity, AudioLines, Disc3, Home, Library, PanelLeft, Search, Share2, SlidersHorizontal, UserCircle, Users } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { NewBadge, useNewFeature } from '@/components/atoms/new-feature';
import { UserAvatar } from '@/components/atoms/user-avatar';
import { Button } from '@/components/ui/button';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';
import { Sidebar, SidebarContent, SidebarFooter, SidebarGroup, SidebarGroupContent, SidebarGroupLabel, SidebarHeader, SidebarMenu, SidebarMenuButton, SidebarMenuItem, SidebarRail, useSidebar } from '@/components/ui/sidebar';
import { useAuthUser } from '@/hooks/use-auth-user';
import { cn, getModifierKey } from '@/lib/utils';
import { useTheme } from '@/providers/ThemeProvider';
import { useActiveNavItem } from './activity-tabs';
import { ChangeServerFallbackDialog, ChangeServerMenuItem } from './change-server-menu-item';
import { SidebarDevices } from './sidebar-devices';
import { SidebarPlatforms } from './sidebar-platforms';
import { SignOutDropdownMenuItem } from './sign-out-dropdown-menu-item';

export function AppSidebar() {
  const { t } = useTranslation();
  const { toggleSidebar, setOpenMobile, state, isMobile } = useSidebar();
  const compact = state === 'collapsed' && !isMobile;
  const isActive = useActiveNavItem();
  const user = useAuthUser();
  const { isNew } = useNewFeature('profileThemes');
  const askMelodySettings = useNewFeature('askMelodySettings');
  const [confirmLocalServerSwitch, setConfirmLocalServerSwitch] = useState(false);
  const navItems = [
    { title: t('AppSidebar.home'), href: '/', icon: Home },
    { title: t('AppSidebar.library'), href: '/library', icon: Library },
    { title: t('AppSidebar.search'), href: '/search', icon: Search },
    { title: t('AppSidebar.activity'), href: '/history', icon: Activity },
  ] as const;
  const adminNavItems = [
    { title: t('Admin.usersTitle'), href: '/admin/users', icon: Users },
    { title: t('AdminSettings.title'), href: '/admin/settings', icon: SlidersHorizontal, isNew: askMelodySettings.isNew },
  ];

  const { skin } = useTheme();
  const Mark = skin === 'vinyl' ? Disc3 : AudioLines;

  return (
    <Sidebar collapsible="icon" variant="sidebar">
      <SidebarHeader className="h-16 border-b p-0 flex items-center justify-center">
        <div className="flex w-full items-center gap-2 px-4 group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:px-0">
          <span className="brand-mark grid size-8 shrink-0 place-items-center rounded-md bg-primary text-primary-foreground">
            <Mark className="size-5" />
          </span>
          <span className="brand-name truncate text-[15px] font-semibold tracking-tight group-data-[collapsible=icon]:hidden">Melody Manager</span>
        </div>
      </SidebarHeader>

      <SidebarContent>
        <SidebarGroup>
          <SidebarGroupLabel>{t('AppSidebar.browse')}</SidebarGroupLabel>
          <SidebarGroupContent>
            <SidebarMenu>
              {navItems.map(({ title, href, icon: Icon }) => {
                const active = isActive(href);
                return (
                  <SidebarMenuItem key={href}>
                    <SidebarMenuButton asChild isActive={active} tooltip={title}>
                      <Link to={href} onClick={() => setOpenMobile(false)}>
                        <Icon className={cn(active && 'text-primary')} />
                        <span className={cn('flex-1', active && 'text-primary')}>{title}</span>
                        {href === '/search' && <kbd className="ml-auto text-[10px] px-1.5 py-0.5 rounded bg-muted text-muted-foreground font-mono border border-border">{getModifierKey('k')}</kbd>}
                      </Link>
                    </SidebarMenuButton>
                  </SidebarMenuItem>
                );
              })}
            </SidebarMenu>
          </SidebarGroupContent>
        </SidebarGroup>

        <SidebarPlatforms />
        <SidebarDevices />

        {user?.role === 'admin' && (
          <SidebarGroup>
            <SidebarGroupLabel>{t('AppSidebar.admin')}</SidebarGroupLabel>
            <SidebarMenu>
              {adminNavItems.map((item) => {
                const Icon = item.icon;
                const active = isActive(item.href);
                return (
                  <SidebarMenuItem key={item.href}>
                    <SidebarMenuButton asChild isActive={active} tooltip={item.title}>
                      <Link to={item.href} onClick={() => setOpenMobile(false)} aria-label={item.title} aria-description={item.isNew ? t('common.new') : undefined}>
                        <span className="relative shrink-0">
                          <Icon className={cn('size-4', active && 'text-primary')} />
                          {item.isNew && compact && <NewBadge dot />}
                        </span>
                        <span className={cn('truncate', active && 'text-primary')}>{item.title}</span>
                        {item.isNew && !compact && <NewBadge />}
                      </Link>
                    </SidebarMenuButton>
                  </SidebarMenuItem>
                );
              })}
            </SidebarMenu>
          </SidebarGroup>
        )}

        <div className="mt-auto hidden justify-end px-2 pb-1 group-data-[collapsible=icon]:justify-center md:flex">
          <Button variant="ghost" size="icon" className="h-7 w-7 text-muted-foreground" onClick={toggleSidebar} aria-label={t('AppSidebar.toggle')} title={t('AppSidebar.toggle')}>
            <PanelLeft className="h-4 w-4" />
          </Button>
        </div>
      </SidebarContent>

      <SidebarFooter className="border-t">
        <SidebarMenu>
          <SidebarMenuItem>
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <SidebarMenuButton size="lg" tooltip={user?.name || 'User'} aria-description={isNew ? t('common.new') : undefined}>
                  <span className="relative shrink-0">
                    <UserAvatar user={user} className="text-xs" />
                    {isNew && <NewBadge dot />}
                  </span>
                  <span className="truncate">{user?.name || 'User'}</span>
                </SidebarMenuButton>
              </DropdownMenuTrigger>
              <DropdownMenuContent className="w-56" align="end" side="top">
                <DropdownMenuLabel className="font-normal">
                  <div className="flex flex-col space-y-1">
                    <p className="text-sm font-medium leading-none">{user?.name || 'User'}</p>
                    <p className="text-xs leading-none text-muted-foreground">{user?.email || 'No email'}</p>
                  </div>
                </DropdownMenuLabel>
                <DropdownMenuSeparator />
                <DropdownMenuItem asChild onSelect={() => setOpenMobile(false)}>
                  <Link to="/profile">
                    <UserCircle />
                    <span>{t('ProfilePage.title')}</span>
                    {isNew && <NewBadge />}
                  </Link>
                </DropdownMenuItem>
                <DropdownMenuItem asChild onSelect={() => setOpenMobile(false)}>
                  <Link to="/shares">
                    <Share2 />
                    {t('AppSidebar.shares')}
                  </Link>
                </DropdownMenuItem>
                <DropdownMenuSeparator />
                <ChangeServerMenuItem onRevocationFailed={() => setConfirmLocalServerSwitch(true)} />
                <SignOutDropdownMenuItem />
              </DropdownMenuContent>
            </DropdownMenu>
          </SidebarMenuItem>
        </SidebarMenu>
        <ChangeServerFallbackDialog open={confirmLocalServerSwitch} onOpenChange={setConfirmLocalServerSwitch} />
      </SidebarFooter>
      <SidebarRail />
    </Sidebar>
  );
}
