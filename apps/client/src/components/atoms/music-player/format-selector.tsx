import { FileAudio } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';
import type { AudioFormat } from '@/contexts/music-player-context';
import { usePointerDismiss } from '@/hooks/use-pointer-dismiss';
import { ControlDot } from './control-dot';

interface FormatSelectorProps {
  audioFormat: AudioFormat;
  onFormatChange: (format: AudioFormat) => void;
  showLabel?: boolean;
}

export function FormatSelector({ audioFormat, onFormatChange, showLabel = false }: FormatSelectorProps) {
  const { t } = useTranslation();
  const dismiss = usePointerDismiss();
  const formatOptions: { value: AudioFormat; label: string }[] = [
    { value: 'source', label: t('FormatSelector.source') },
    { value: 'mp3', label: t('FormatSelector.mp3') },
    { value: 'aac', label: t('FormatSelector.aac') },
    { value: 'flac', label: t('FormatSelector.flac') },
    { value: 'wav', label: t('FormatSelector.wav') },
  ];

  return (
    <DropdownMenu modal={showLabel}>
      <DropdownMenuTrigger asChild {...dismiss.trigger}>
        <Button variant={showLabel ? 'outline' : 'ghost'} size={showLabel ? 'sm' : 'icon'} className={showLabel ? undefined : 'group relative h-9 w-9 rounded-full'} title={t('FormatSelector.selectFormat')}>
          <FileAudio className="h-4 w-4" />
          {showLabel ? t('FormatSelector.selectFormat') : <ControlDot />}
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align={showLabel ? 'start' : 'end'} className="z-[200] w-48" {...dismiss.content}>
        <DropdownMenuLabel>{t('FormatSelector.audioFormat')}</DropdownMenuLabel>
        <DropdownMenuSeparator />

        {formatOptions.map((option) => (
          <DropdownMenuItem key={option.value} onClick={() => onFormatChange(option.value)} className={audioFormat === option.value ? 'bg-accent font-semibold' : ''}>
            {option.label}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
