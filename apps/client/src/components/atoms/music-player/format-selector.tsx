import { FileAudio } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';
import { Slider } from '@/components/ui/slider';
import type { AudioFormat } from '@/contexts/music-player-context';
import { usePointerDismiss } from '@/hooks/use-pointer-dismiss';
import { useCrossfade } from '@/hooks/use-up-next';
import { CROSSFADE_MAX } from '@/lib/crossfade';
import { ControlDot } from './control-dot';

interface FormatSelectorProps {
  audioFormat: AudioFormat;
  onFormatChange: (format: AudioFormat) => void;
}

export function FormatSelector({ audioFormat, onFormatChange }: FormatSelectorProps) {
  const { t } = useTranslation();
  const dismiss = usePointerDismiss();
  const [crossfade, setCrossfade] = useCrossfade();
  const formatOptions: { value: AudioFormat; label: string }[] = [
    { value: 'source', label: t('FormatSelector.source') },
    { value: 'mp3', label: t('FormatSelector.mp3') },
    { value: 'aac', label: t('FormatSelector.aac') },
    { value: 'flac', label: t('FormatSelector.flac') },
    { value: 'wav', label: t('FormatSelector.wav') },
  ];

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild {...dismiss.trigger}>
        <Button variant="ghost" size="icon" className="group relative h-9 w-9 rounded-full" title={t('FormatSelector.selectFormat')}>
          <FileAudio className="h-4 w-4" />
          <ControlDot />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-56" {...dismiss.content}>
        <DropdownMenuLabel>{t('FormatSelector.audioFormat')}</DropdownMenuLabel>
        <DropdownMenuSeparator />

        {formatOptions.map((option) => (
          <DropdownMenuItem key={option.value} onClick={() => onFormatChange(option.value)} className={audioFormat === option.value ? 'bg-accent font-semibold' : ''}>
            {option.label}
          </DropdownMenuItem>
        ))}

        <DropdownMenuSeparator />
        <DropdownMenuLabel className="flex items-center justify-between gap-2 whitespace-nowrap">
          <span>{t('FormatSelector.crossfade')}</span>
          <span className="text-xs font-normal tabular-nums text-muted-foreground">{crossfade > 0 ? t('FormatSelector.crossfadeSeconds', { count: crossfade }) : t('FormatSelector.crossfadeOff')}</span>
        </DropdownMenuLabel>
        <div className="px-2 pb-2 pt-1">
          <Slider aria-label={t('FormatSelector.crossfade')} value={[crossfade]} min={0} max={CROSSFADE_MAX} step={1} onValueChange={([value]) => setCrossfade(value)} className="w-full" />
        </div>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
