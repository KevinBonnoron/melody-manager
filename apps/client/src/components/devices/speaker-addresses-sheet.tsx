import { Plus, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { providerCollection } from '@/collections/provider.collection';
import { Button } from '@/components/ui/button';
import { FormSheet } from '@/components/ui/form-sheet';
import { Input } from '@/components/ui/input';
import { Switch } from '@/components/ui/switch';
import { useDevices } from '@/hooks/use-devices';
import { useSpeakers } from '@/hooks/use-speakers';
import { cn } from '@/lib/utils';
import type { Provider } from '@/shared';
import { isSpeakerAddress, withDiscovered } from './speaker-address';

interface Props {
  provider: Provider;
  title: string;
  onClose: () => void;
}

export function SpeakerAddressesSheet({ provider, title, onClose }: Props) {
  const { t } = useTranslation();
  const { speakers, write } = useSpeakers(provider.type);
  const { speakers: live } = useDevices();
  const discovered = live.filter((d) => d.type === provider.type).map((d) => d.ipAddress);
  const answering = new Set(discovered);

  const [initial] = useState(() => withDiscovered(speakers, discovered));
  const [rows, setRows] = useState(initial);
  const [draft, setDraft] = useState('');

  const address = draft.trim();
  const valid = isSpeakerAddress(address);
  const duplicate = valid && rows.some((s) => s.address === address);
  const dirty = !!address || rows.length !== initial.length || rows.some((speaker, index) => speaker.address !== initial[index].address || speaker.enabled !== initial[index].enabled);

  const add = () => {
    if (!valid || duplicate) {
      return;
    }

    setRows([...rows, { address, enabled: true }]);
    setDraft('');
  };

  const submit = async () => {
    await write(address ? [...rows, { address, enabled: true }] : rows);
    if (!provider.enabled) {
      await providerCollection.update(provider.id, (draft) => {
        draft.enabled = true;
      }).isPersisted.promise;
    }
    toast.success(t('ProviderCardActions.providerUpdatedSuccess', { title }));
  };

  return (
    <FormSheet title={title} description={t('DevicesPage.addressesDescription')} dirty={dirty} valid={!address || (valid && !duplicate)} allowPristine={!provider.enabled || initial.length > speakers.length} onSubmit={submit} onClose={onClose}>
      <ul className="space-y-2">
        {rows.map((speaker) => {
          const found = answering.has(speaker.address);
          return (
            <li key={speaker.address} className="flex items-center gap-2 rounded-lg border border-border px-3 py-2">
              <span className={cn('h-1.5 w-1.5 shrink-0 rounded-full', found ? 'bg-success shadow-[0_0_6px_var(--success)]' : 'bg-muted-foreground/50')} title={found ? t('DevicesPage.answering') : t('DevicesPage.silent')} />
              <span className={cn('min-w-0 flex-1 truncate font-mono text-[13px]', !speaker.enabled && 'text-muted-foreground line-through')}>{speaker.address}</span>
              <Switch checked={speaker.enabled} aria-label={t('DevicesPage.useSpeaker', { address: speaker.address })} onCheckedChange={(next) => setRows(rows.map((s) => (s.address === speaker.address ? { ...s, enabled: next } : s)))} />
              <span title={found ? t('DevicesPage.cannotForget') : undefined}>
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  className="h-8 w-8 shrink-0 text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                  disabled={found}
                  aria-label={t('DevicesPage.forget', { address: speaker.address })}
                  onClick={() => setRows(rows.filter((s) => s.address !== speaker.address))}
                >
                  <Trash2 className="h-4 w-4" />
                </Button>
              </span>
            </li>
          );
        })}
      </ul>
      {rows.length === 0 && <p className="text-sm text-muted-foreground">{t('DevicesPage.noAddresses')}</p>}

      <div className="space-y-1.5">
        <div className="flex gap-2">
          <Input
            value={draft}
            onChange={(event) => setDraft(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === 'Enter') {
                event.preventDefault();
                add();
              }
            }}
            placeholder={t('DevicesPage.addPlaceholder')}
            aria-label={t('DevicesPage.add')}
            aria-invalid={address.length > 0 && !valid}
            className="font-mono text-[13px]"
          />
          <Button type="button" variant="outline" disabled={!valid || duplicate} onClick={add} aria-label={t('DevicesPage.add')}>
            <Plus className="h-4 w-4" />
          </Button>
        </div>
        {address.length > 0 && !valid && <p className="text-destructive text-xs">{t('DevicesPage.notAnAddress')}</p>}
        {duplicate && <p className="text-muted-foreground text-xs">{t('DevicesPage.alreadyKnown')}</p>}
      </div>
    </FormSheet>
  );
}
