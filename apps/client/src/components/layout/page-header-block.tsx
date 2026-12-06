import type { ReactNode } from 'react';
import { Skeleton } from '@/components/ui/skeleton';

interface Props {
  media: ReactNode;
  title: string;
  subtitle: ReactNode;
  description?: string;
  actions: ReactNode;
  menu?: ReactNode;
}

export function PageHeader({ media, title, subtitle, description, actions, menu }: Props) {
  return (
    <div className="mb-8 flex flex-row gap-4 md:gap-6">
      <div className="h-20 w-20 shrink-0 md:h-32 md:w-32 xl:h-40 xl:w-40">{media}</div>

      <div className="flex min-w-0 flex-1 flex-col justify-center gap-1.5 md:justify-end md:gap-2">
        <h1 className="truncate text-2xl font-bold leading-tight md:text-4xl xl:text-5xl" title={title}>
          {title}
        </h1>
        <p className="flex flex-wrap items-center gap-x-1.5 text-sm text-muted-foreground md:text-base">{subtitle}</p>
        {description && <p className="hidden line-clamp-2 text-sm text-muted-foreground md:block">{description}</p>}

        <div className="mt-1 flex items-center gap-2 md:mt-2 md:gap-3">
          {actions}
          {menu}
        </div>
      </div>
    </div>
  );
}

/** Placeholder with the exact layout of `PageHeader`, so the page does not shift once loaded. */
export function PageHeaderSkeleton({ mediaClassName = 'rounded-xl' }: { mediaClassName?: string }) {
  return (
    <div className="mb-8 flex flex-row gap-4 md:gap-6">
      <Skeleton className={`h-20 w-20 shrink-0 md:h-32 md:w-32 xl:h-40 xl:w-40 ${mediaClassName}`} />

      <div className="flex min-w-0 flex-1 flex-col justify-center gap-1.5 md:justify-end md:gap-2">
        <div className="flex h-[1.875rem] items-center md:h-[2.8125rem] xl:h-[3.75rem]">
          <Skeleton className="h-6 w-3/4 max-w-2xl md:h-9 xl:h-11" />
        </div>
        <div className="flex h-5 items-center md:h-6">
          <Skeleton className="h-3.5 w-48 md:h-4 md:w-72" />
        </div>

        <div className="mt-1 flex items-center gap-2 md:mt-2 md:gap-3">
          <Skeleton className="h-9 w-9 rounded-md sm:h-10 sm:w-32" />
          <Skeleton className="h-9 w-9 rounded-md sm:w-24" />
          <Skeleton className="h-9 w-9 rounded-md" />
        </div>
      </div>
    </div>
  );
}
