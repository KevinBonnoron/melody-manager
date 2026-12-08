import { type ReactNode, useEffect } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import { SheetDescription, SheetFooter, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { inspector } from './inspector-store';

interface Props {
  title: string;
  description: string;
  dirty: number;
  valid: boolean;
  onSave: () => void;
  children: ReactNode;
}

const FORM_ID = 'inspector-form';

export function InspectorFrame({ title, description, dirty, valid, onSave, children }: Props) {
  const { t } = useTranslation();
  useEffect(() => {
    inspector.setDirty(dirty);
  }, [dirty]);

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <SheetHeader className="pr-10">
        <SheetTitle className="truncate">{title}</SheetTitle>
        <SheetDescription>{description}</SheetDescription>
      </SheetHeader>
      <form
        id={FORM_ID}
        className="flex-1 space-y-5 overflow-y-auto px-4 pb-4"
        onSubmit={(event) => {
          event.preventDefault();
          if (dirty > 0 && valid) {
            onSave();
          }
        }}
      >
        {children}
      </form>
      <SheetFooter className="flex-row justify-end border-t">
        <Button type="button" variant="outline" onClick={inspector.requestClose}>
          {t('Editor.cancel')}
        </Button>
        <Button type="submit" form={FORM_ID} disabled={dirty === 0 || !valid}>
          {dirty > 0 ? t('Editor.saveCount', { count: dirty }) : t('Editor.save')}
        </Button>
      </SheetFooter>
    </div>
  );
}
