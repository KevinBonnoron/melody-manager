import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from '@/components/ui/alert-dialog';
import { Sheet, SheetContent } from '@/components/ui/sheet';
import { AlbumInspector } from './album-inspector';
import { ArtistInspector } from './artist-inspector';
import { type InspectorTarget, inspector, useInspectorState } from './inspector-store';
import { TrackInspector } from './track-inspector';

export function MetadataInspector() {
  const { t } = useTranslation();
  const { target, askingToDiscard } = useInspectorState();
  const [shown, setShown] = useState<InspectorTarget | null>(target);
  if (target && target !== shown) {
    setShown(target);
  }

  return (
    <>
      <Sheet open={target !== null} onOpenChange={(open) => !open && inspector.requestClose()}>
        <SheetContent className="w-full gap-0 sm:max-w-md">
          {shown?.kind === 'album' && <AlbumInspector key={shown.session} ids={shown.ids} initial={shown.draft} />}
          {shown?.kind === 'track' && <TrackInspector key={shown.session} ids={shown.ids} initial={shown.draft} />}
          {shown?.kind === 'artist' && <ArtistInspector key={shown.session} id={shown.ids[0]} initial={shown.draft} />}
        </SheetContent>
      </Sheet>

      <AlertDialog open={askingToDiscard} onOpenChange={(open) => !open && inspector.keepEditing()}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('Editor.discardTitle')}</AlertDialogTitle>
            <AlertDialogDescription>{t('Editor.discardDescription')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('Editor.keepEditing')}</AlertDialogCancel>
            <AlertDialogAction variant="destructive" onClick={inspector.discard}>
              {t('Editor.discard')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}
