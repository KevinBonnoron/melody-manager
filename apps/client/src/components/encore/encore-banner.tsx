import { Link } from '@tanstack/react-router';
import { ChevronRight, Sparkles } from 'lucide-react';
import { useTranslation } from 'react-i18next';

export function EncoreBanner({ year }: { year?: number }) {
  const { t } = useTranslation();
  return (
    <Link
      to="/encore"
      search={year ? { year } : {}}
      className="group relative flex items-center gap-4 overflow-hidden rounded-2xl p-4 text-white shadow-lg transition-transform hover:scale-[1.01] sm:p-5"
      style={{ background: 'linear-gradient(120deg, oklch(0.42 0.18 var(--hue)), oklch(0.32 0.16 calc(var(--hue) + 70)))' }}
    >
      <div className="encore-blob" style={{ background: 'oklch(0.65 0.22 calc(var(--hue) + 40))', width: '40%', top: '-60%', right: '-5%' }} />
      <div className="relative flex h-11 w-11 shrink-0 items-center justify-center rounded-full bg-white/15">
        <Sparkles className="h-5 w-5" />
      </div>
      <div className="relative min-w-0 flex-1">
        <p className="font-bold">{year ? t('Encore.banner.titleYear', { year }) : t('Encore.banner.title')}</p>
        <p className="text-sm text-white/80">{t('Encore.banner.subtitle')}</p>
      </div>
      <ChevronRight className="relative h-5 w-5 shrink-0 transition-transform group-hover:translate-x-1" />
    </Link>
  );
}
