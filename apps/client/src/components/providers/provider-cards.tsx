import { Link } from '@tanstack/react-router';
import { type LucideIcon, Plus, SlidersHorizontal } from 'lucide-react';
import { type CSSProperties, type ReactNode, useContext } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { DialogClose, DialogPageContext } from '@/components/ui/dialog';
import { getSourceColor } from '@/lib/source-colors';
import { cn } from '@/lib/utils';
import type { ProviderIcon } from './provider-info';
import { ProviderMark } from './provider-mark';

export function ProviderSummary({ metrics, children }: { metrics: ReactNode; children: ReactNode }) {
  return (
    <Card className="provider-summary mb-7 flex-row flex-wrap items-center gap-x-8 gap-y-4 px-5 py-5">
      {metrics}
      <div className="ml-auto flex flex-wrap items-center gap-2">{children}</div>
    </Card>
  );
}

export function ProviderSection({ title, description, children }: { title: string; description?: string; children: ReactNode }) {
  return (
    <section className="provider-section mb-7 last:mb-0">
      <h3 className="text-sm font-semibold">{title}</h3>
      {description && <p className="mt-1 text-[13px] text-muted-foreground">{description}</p>}
      <div className="mt-3 grid gap-3.5 [grid-template-columns:repeat(auto-fill,minmax(min(100%,340px),1fr))]">{children}</div>
    </section>
  );
}

export function ProviderMetric({ value, label }: { value: number; label: string }) {
  return (
    <div className="provider-metric flex flex-col gap-0.5">
      <div className="text-sm font-semibold tabular-nums">{value.toLocaleString()}</div>
      <div className="text-[10.5px] uppercase tracking-[0.06em] text-muted-foreground">{label}</div>
    </div>
  );
}

export function ProviderAction({ icon: Icon, label, destructive = false, onClick }: { icon: LucideIcon; label: string; destructive?: boolean; onClick: () => void }) {
  return (
    <Button variant="ghost" size="icon" className={cn('h-8 w-8 shrink-0 text-muted-foreground hover:text-foreground', destructive && 'hover:bg-destructive/10 hover:text-destructive')} onClick={onClick} aria-label={label} title={label}>
      <Icon className="h-4 w-4" />
    </Button>
  );
}

interface ProviderCardProps {
  type: string;
  title: string;
  icon: ProviderIcon;
}

interface ActiveProps extends ProviderCardProps {
  to: '/devices/$type' | '/sources/$type';
  status: string;
  active: boolean;
  metrics: ReactNode;
  children: ReactNode;
}

export function ActiveProviderCard({ type, title, icon, to, status, active, metrics, children }: ActiveProps) {
  const inDialog = useContext(DialogPageContext);
  const link = (
    <Link to={to} params={{ type }} className="flex min-w-0 items-center gap-3 after:absolute after:inset-0 after:rounded-[inherit]">
      <ProviderMark provider={type} size="lg" icon={icon} className="provider-mark" />
      <span className="provider-title min-w-0 truncate text-[15px] font-semibold">{title}</span>
    </Link>
  );
  return (
    <Card className="provider-card relative gap-3.5 px-[18px] pt-[18px] pb-4 transition-colors hover:border-[var(--plat)]" style={{ '--plat': getSourceColor(type) } as CSSProperties}>
      <div className="flex flex-col gap-1.5">
        {inDialog ? <DialogClose asChild>{link}</DialogClose> : link}
        <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
          <span className={cn('size-1.5 rounded-full', active ? 'bg-success shadow-[0_0_6px_var(--success)]' : 'bg-muted-foreground/50')} />
          {status}
        </div>
      </div>
      <div className="provider-metrics flex flex-wrap gap-x-6 gap-y-2 border-y pt-2.5 pb-2">{metrics}</div>
      <div className="provider-actions relative mt-auto flex items-center justify-end gap-1 empty:hidden">{children}</div>
    </Card>
  );
}

interface AvailableProps extends ProviderCardProps {
  subtitle?: string;
  label?: string;
  onConfigure?: () => void;
  onConnect?: () => void;
}

export function AvailableProviderCard({ type, title, subtitle, icon, label, onConfigure, onConnect }: AvailableProps) {
  const { t } = useTranslation();
  const start = onConnect ?? onConfigure;
  return (
    <Card className="provider-card group flex-row items-center gap-2 bg-transparent p-3.5 shadow-none transition-colors hover:border-[var(--plat)] hover:bg-card" style={{ '--plat': getSourceColor(type) } as CSSProperties}>
      <button type="button" onClick={start} disabled={!start} aria-label={label ?? `${onConnect ? t('AppSidebar.connect') : t('SourcesPage.serverSettings')} ${title}`} className="flex min-w-0 flex-1 items-center gap-3 text-left disabled:cursor-default">
        <ProviderMark provider={type} size="md" icon={icon} className="provider-mark" />
        <span className="min-w-0 flex-1">
          <span className="provider-title block truncate text-sm font-semibold">{title}</span>
          {subtitle && <span className="block truncate text-[11.5px] text-muted-foreground">{subtitle}</span>}
        </span>
        {start && <span className="provider-start grid size-7 shrink-0 place-items-center rounded-full bg-muted text-muted-foreground transition-colors group-hover:bg-[var(--plat)] group-hover:text-white">{onConnect ? <Plus className="size-3.5" /> : <SlidersHorizontal className="size-3.5" />}</span>}
      </button>
      {onConnect && onConfigure && <ProviderAction icon={SlidersHorizontal} label={t('SourcesPage.serverSettings')} onClick={onConfigure} />}
    </Card>
  );
}
