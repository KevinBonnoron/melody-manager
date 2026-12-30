import { and, eq, useLiveQuery } from '@tanstack/react-db';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { connectionCollection } from '@/collections/connection.collection';
import { providerConfigCollection } from '@/collections/provider-config.collection';
import { useAuthUser } from '@/hooks/use-auth-user';
import { usePlugins } from '@/hooks/use-plugins';
import type { Connection, Provider } from '@/shared';
import { Checkbox } from '../ui/checkbox';
import { ConfirmDialog } from '../ui/confirm-dialog';
import { FormSheet } from '../ui/form-sheet';
import { Input } from '../ui/input';
import { Label } from '../ui/label';
import { Textarea } from '../ui/textarea';
import { getDefaultConfigForType } from './available-provider-types';
import { saveProviderConfig } from './provider-config';
import { type FieldConfig, getProviderInfoFromManifests } from './provider-info';

interface Props {
  type: string;
  onClose: () => void;
}

export function ProviderConfigSheet({ type, createCategory, onClose }: Props & { createCategory?: Provider['category'] }) {
  const { t } = useTranslation();
  const { data: serverConfig, isReady } = useLiveQuery({
    query: (q) =>
      q
        .from({ configs: providerConfigCollection })
        .where(({ configs }) => eq(configs.type, type))
        .findOne(),
  });

  if (!isReady) {
    return null;
  }

  return (
    <ProviderFormSheet
      type={type}
      initialConfig={serverConfig?.config}
      allowPristine={!serverConfig || !!createCategory}
      onClose={onClose}
      onSubmit={async (config, title) => {
        await saveProviderConfig(type, config, serverConfig, createCategory);
        toast.success(createCategory ? t('ProviderCardActions.providerConnectedSuccess', { title }) : t('ProviderCardActions.providerUpdatedSuccess', { title }));
      }}
    />
  );
}

export function ProviderConnectionSheet({ type, onClose, elevated }: Props & { elevated?: boolean }) {
  const { t } = useTranslation();
  const user = useAuthUser();
  const { data: connection, isReady } = useLiveQuery({
    query: (q) =>
      q
        .from({ connections: connectionCollection })
        .where(({ connections }) => and(eq(connections.type, type), eq(connections.user, user.id)))
        .findOne(),
  });

  if (!isReady) {
    return null;
  }

  return (
    <ProviderFormSheet
      type={type}
      connection
      initialConfig={connection?.config}
      allowPristine={!connection?.enabled}
      submitLabel={!connection ? t('ProviderCardActions.add') : connection.enabled ? undefined : t('ProviderCardActions.connect')}
      onClose={onClose}
      elevated={elevated}
      onSubmit={async (config, title) => {
        const tx = connection
          ? connectionCollection.update(connection.id, (draft) => {
              draft.config = config;
              draft.enabled = true;
            })
          : connectionCollection.insert({ id: connectionCollection.utils.newId(), type, user: user.id, config, enabled: true } as Connection);
        await tx.isPersisted.promise;
        toast.success(connection?.enabled ? t('ProviderCardActions.providerUpdatedSuccess', { title }) : t('ProviderCardActions.providerConnectedSuccess', { title }));
      }}
    />
  );
}

interface FormProps extends Props {
  initialConfig?: Record<string, unknown>;
  connection?: boolean;
  elevated?: boolean;
  allowPristine: boolean;
  submitLabel?: string;
  onSubmit: (config: Record<string, unknown>, title: string) => Promise<void>;
}

function fieldValue(field: FieldConfig, value: unknown) {
  return field.type === 'checkbox' ? !!value : String(value ?? '');
}

function missing(field: FieldConfig, value: unknown) {
  const input = fieldValue(field, value);
  return field.required && typeof input === 'string' && !input.trim();
}

function ProviderFormSheet({ type, initialConfig, connection, elevated, allowPristine, submitLabel, onSubmit, onClose }: FormProps) {
  const { t } = useTranslation();
  const { manifests } = usePlugins();
  const info = getProviderInfoFromManifests(t, manifests)[type];
  const id = useId();
  const [initial] = useState(() => initialConfig ?? getDefaultConfigForType(manifests, type, connection));
  const [config, setConfig] = useState(initial);
  const [touched, setTouched] = useState<Record<string, boolean>>({});
  if (!info) {
    return null;
  }

  const fields = (connection ? info.connectionFields : info.fields) ?? [];
  const dirty = fields.some((field) => fieldValue(field, config[field.key]) !== fieldValue(field, initial[field.key]));
  const valid = !fields.some((field) => missing(field, config[field.key]));

  if (fields.length === 0 && !info.isAutoDiscovery) {
    return <ConfirmDialog title={info.title} description={info.description} label={submitLabel ?? t('ProviderCardActions.add')} pendingLabel={t('Editor.saving')} errorMessage={t('ProviderCardActions.providerSaveError', { title: info.title })} onConfirm={() => onSubmit(config, info.title)} onClose={onClose} />;
  }

  return (
    <FormSheet title={info.title} description={info.description} dirty={dirty} valid={valid} allowPristine={allowPristine} submitLabel={submitLabel} onSubmit={() => onSubmit(config, info.title)} onClose={onClose} elevated={elevated}>
      {info.isAutoDiscovery && (
        <div className="text-muted-foreground text-sm">
          <p className="mb-4">{info.discoveryHelp}</p>
          <div className="bg-muted/50 space-y-2 rounded-lg p-4">
            <p className="font-medium">{t('ProviderCardActions.networkRequirements')}</p>
            <ul className="list-inside list-disc space-y-1 text-xs">
              <li>{t('ProviderCardActions.sonosRequirement1')}</li>
              <li>{t('ProviderCardActions.sonosRequirement2')}</li>
              <li>{t('ProviderCardActions.sonosRequirement3')}</li>
            </ul>
          </div>
        </div>
      )}
      {fields.map((field) => {
        const { key } = field;
        const fieldId = `${id}-${key}`;
        const update = (value: string | boolean) => setConfig((prev) => ({ ...prev, [key]: value }));
        const value = fieldValue(field, config[key]);
        if (typeof value === 'boolean') {
          return (
            <div key={key} className="space-y-2">
              <div className="flex items-center gap-2">
                <Checkbox id={fieldId} checked={value} onCheckedChange={(checked) => update(checked === true)} />
                <Label htmlFor={fieldId} className="cursor-pointer">
                  {field.label}
                </Label>
              </div>
              {field.help && <p className="text-muted-foreground text-xs">{field.help}</p>}
            </div>
          );
        }

        const invalid = touched[key] && missing(field, config[key]);
        const props = {
          id: fieldId,
          value,
          placeholder: field.placeholder,
          required: field.required,
          'aria-invalid': invalid,
          onChange: (event: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) => update(event.target.value),
          onBlur: field.required && !touched[key] ? () => setTouched((prev) => ({ ...prev, [key]: true })) : undefined,
        };
        return (
          <div key={key} className="space-y-2">
            <Label htmlFor={fieldId}>{field.label}</Label>
            {field.type === 'textarea' ? <Textarea {...props} className="field-sizing-fixed min-h-0 font-mono" rows={10} /> : <Input {...props} type={field.type} />}
            {invalid ? <p className="text-destructive text-xs">{t('forms.errors.required')}</p> : field.help && <p className="text-muted-foreground text-xs">{field.help}</p>}
          </div>
        );
      })}
    </FormSheet>
  );
}
