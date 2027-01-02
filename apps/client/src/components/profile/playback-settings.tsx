import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { Button } from '@/components/ui/button';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { useAuthUser } from '@/hooks/use-auth-user';
import { LOUDNESS_TARGETS, loudnessTarget } from '@/lib/loudness';
import { pb } from '@/lib/pocketbase';
import { cn } from '@/lib/utils';
import type { User } from '@/shared';

type PlaybackFields = Partial<Pick<User, 'normalizeLoudness' | 'loudnessTarget'>>;

export function useLoudnessSettings() {
  const { t } = useTranslation();
  const user = useAuthUser();
  const [saving, setSaving] = useState(false);
  const enabled = user.normalizeLoudness === true;
  const target = loudnessTarget(user.loudnessTarget);

  const save = async (fields: PlaybackFields) => {
    setSaving(true);
    try {
      await pb.collection('users').update(user.id, fields, { requestKey: null });
    } catch {
      toast.error(t('Playback.saveError'));
    } finally {
      setSaving(false);
    }
  };

  return { enabled, target, save, saving };
}

export function LoudnessSettings() {
  const { t } = useTranslation();
  const id = useId();
  const { enabled, target, save, saving } = useLoudnessSettings();

  return (
    <div className="space-y-4 p-4">
      <div className="flex items-center justify-between gap-3">
        <div className="min-w-0">
          <Label htmlFor={id} className="font-semibold">
            {t('Playback.normalize')}
          </Label>
          <p className="text-[13px] leading-snug text-muted-foreground">{t('Playback.normalizeAbout')}</p>
        </div>
        <Switch id={id} checked={enabled} disabled={saving} onCheckedChange={(checked) => void save({ normalizeLoudness: checked })} />
      </div>

      <div className={cn('space-y-2', !enabled && 'opacity-50')}>
        <h4 className="text-[13px] font-medium">{t('Playback.target')}</h4>
        <div className="flex flex-wrap gap-2">
          {LOUDNESS_TARGETS.map(({ id, lufs }) => (
            <Button key={id} type="button" size="sm" variant={target === lufs ? 'default' : 'outline'} aria-pressed={target === lufs} disabled={!enabled || saving} onClick={() => void save({ loudnessTarget: lufs })}>
              {t(`Playback.targets.${id}`)}
              <span className="tabular-nums opacity-70">{lufs} LUFS</span>
            </Button>
          ))}
        </div>
        <p className="text-[11px] leading-snug text-muted-foreground">{t('Playback.targetAbout')}</p>
      </div>
    </div>
  );
}
