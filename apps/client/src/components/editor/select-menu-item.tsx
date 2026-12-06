import { MoreVertical, SquareCheckBig } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';
import { useAuthUser } from '@/hooks/use-auth-user';
import { useMenuFocus } from '@/hooks/use-menu-focus';
import { afterMenuCloses } from '@/lib/utils';
import { selection } from './selection';

export function SelectMenuItem({ label }: { label: string }) {
  return (
    <DropdownMenuItem onSelect={() => afterMenuCloses(selection.enterMode)}>
      <SquareCheckBig className="h-4 w-4 mr-2" />
      {label}
    </DropdownMenuItem>
  );
}

export function SelectionPageMenu() {
  const { t } = useTranslation();
  const menuFocus = useMenuFocus();
  const isAdmin = useAuthUser().role === 'admin';
  if (!isAdmin) {
    return null;
  }

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="icon" className="h-8 w-8" aria-label={t('Selection.pageActions')} {...menuFocus.triggerProps}>
          <MoreVertical className="h-4 w-4" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" {...menuFocus.contentProps}>
        <SelectMenuItem label={t('Selection.enter')} />
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
