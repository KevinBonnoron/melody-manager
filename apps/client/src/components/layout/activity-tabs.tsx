import { Link, useLocation } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import { SectionTabRow, sectionTabClass } from '@/components/atoms/section-tabs';

const views = [
  { id: '/history', label: 'HistoryPage.title' },
  { id: '/stats', label: 'StatsPage.title' },
] as const;

function activityView(pathname: string) {
  return views.find(({ id }) => pathname === id || pathname === `${id}/`)?.id;
}

export function useActiveNavItem() {
  const path = useLocation({ select: ({ pathname }) => (activityView(pathname) ? '/history' : pathname) });
  return (href: string) => path === href || (href !== '/' && path.startsWith(`${href}/`));
}

export function ActivityTabs() {
  const active = useLocation({ select: ({ pathname }) => activityView(pathname) });
  const { t } = useTranslation();
  if (!active) {
    return null;
  }
  return (
    <nav aria-label={t('AppSidebar.activity')}>
      <SectionTabRow active={active}>
        {views.map(({ id, label }) => (
          <Link key={id} to={id} aria-current={id === active ? 'page' : undefined} className={sectionTabClass(id === active)}>
            {t(label)}
          </Link>
        ))}
      </SectionTabRow>
    </nav>
  );
}
