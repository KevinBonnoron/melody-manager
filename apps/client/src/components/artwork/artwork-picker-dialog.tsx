import { AlertCircle, ImageOff } from 'lucide-react';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { type ArtworkCandidate, type ArtworkKind, artworkClient, artworkErrorMessage } from '@/clients/artwork.client';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Skeleton } from '@/components/ui/skeleton';
import { cn } from '@/lib/utils';

interface Props {
  kind: ArtworkKind;
  id: string;
  name: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onPick: (candidate: ArtworkCandidate) => void;
}

type Search = { status: 'loading' } | { status: 'error'; message: string } | { status: 'ready'; candidates: ArtworkCandidate[] };

const PLACEHOLDER_COUNT = 6;

export function ArtworkPickerDialog({ kind, id, name, open, onOpenChange, onPick }: Props) {
  const { t } = useTranslation();
  const [search, setSearch] = useState<Search>({ status: 'loading' });
  const [attempt, setAttempt] = useState(0);

  // biome-ignore lint/correctness/useExhaustiveDependencies: attempt is the retry signal, nothing reads it
  useEffect(() => {
    if (!open) {
      return;
    }

    const controller = new AbortController();
    setSearch({ status: 'loading' });
    artworkClient
      .candidates(kind, id, { signal: controller.signal })
      .then(({ candidates }) => setSearch({ status: 'ready', candidates }))
      .catch((error: unknown) => {
        if (!controller.signal.aborted) {
          setSearch({ status: 'error', message: artworkErrorMessage(error, '') });
        }
      });
    return () => controller.abort();
  }, [open, kind, id, attempt]);

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{t('Artwork.picker.title')}</DialogTitle>
          <DialogDescription>{t('Artwork.picker.description', { name })}</DialogDescription>
        </DialogHeader>
        <div className="max-h-[60vh] overflow-y-auto">
          {search.status === 'loading' && (
            <div className="grid grid-cols-2 gap-3 sm:grid-cols-3" aria-busy="true">
              {Array.from({ length: PLACEHOLDER_COUNT }, (_, index) => `placeholder-${index}`).map((key) => (
                <div key={key} className="flex flex-col gap-2">
                  <Skeleton className={cn('aspect-square w-full', kind === 'artist' && 'rounded-full')} />
                  <Skeleton className="h-3 w-3/4" />
                  <Skeleton className="h-3 w-1/2" />
                </div>
              ))}
            </div>
          )}
          {search.status === 'error' && (
            <div className="flex flex-col items-center gap-3 py-10 text-center">
              <AlertCircle className="h-8 w-8 text-destructive" />
              <div>
                <p className="text-sm font-medium">{t('Artwork.picker.errorTitle')}</p>
                {search.message && <p className="text-xs text-muted-foreground break-words">{search.message}</p>}
              </div>
              <Button variant="outline" size="sm" onClick={() => setAttempt((n) => n + 1)}>
                {t('Artwork.picker.retry')}
              </Button>
            </div>
          )}
          {search.status === 'ready' && search.candidates.length === 0 && (
            <div className="flex flex-col items-center gap-3 py-10 text-center text-muted-foreground">
              <ImageOff className="h-8 w-8" />
              <p className="text-sm">{t('Artwork.picker.empty', { kind: t(`Artwork.kinds.${kind}`) })}</p>
            </div>
          )}
          {search.status === 'ready' && search.candidates.length > 0 && (
            <ul className="grid grid-cols-2 gap-3 sm:grid-cols-3">
              {search.candidates.map((candidate) => (
                <li key={candidate.url}>
                  <CandidateTile
                    kind={kind}
                    candidate={candidate}
                    onPick={() => {
                      onPick(candidate);
                      onOpenChange(false);
                    }}
                  />
                </li>
              ))}
            </ul>
          )}
        </div>
      </DialogContent>
    </Dialog>
  );
}

function CandidateTile({ kind, candidate, onPick }: { kind: ArtworkKind; candidate: ArtworkCandidate; onPick: () => void }) {
  const { t } = useTranslation();
  const hasSize = candidate.width !== undefined && candidate.height !== undefined && candidate.width > 0 && candidate.height > 0;
  return (
    <button type="button" onClick={onPick} className="group flex w-full flex-col gap-2 rounded-lg p-1.5 text-left transition-colors hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
      <div className={cn('relative aspect-square w-full overflow-hidden bg-muted', kind === 'artist' ? 'rounded-full' : 'rounded-md')}>
        <img src={candidate.thumbUrl} alt={candidate.title} loading="lazy" referrerPolicy="no-referrer" className="h-full w-full object-cover" />
      </div>
      <div className="min-w-0 space-y-1">
        <p className="truncate text-sm font-medium">{candidate.title}</p>
        {candidate.subtitle && <p className="truncate text-xs text-muted-foreground">{candidate.subtitle}</p>}
        <div className="flex flex-wrap items-center gap-1">
          <Badge variant="secondary">{t(`Artwork.sources.${candidate.source}`)}</Badge>
          {hasSize && <span className="text-[11px] tabular-nums text-muted-foreground">{t('Artwork.picker.dimensions', { width: candidate.width, height: candidate.height })}</span>}
        </div>
      </div>
    </button>
  );
}
