import type { TFunction } from 'i18next';
import { Cast, HardDrive, Music2, Speaker } from 'lucide-react';
import type { ComponentType } from 'react';
import i18n from '@/i18n';
import type { ConfigSchemaItem, PluginManifest } from '@/shared';
import { BandcampIcon, SoundCloudIcon, SpotifyIcon, YoutubeIcon } from './brand-icons';

export type ProviderIcon = ComponentType<{ className?: string }>;

export interface FieldConfig {
  key: string;
  label: string;
  type: 'text' | 'password' | 'textarea' | 'checkbox' | 'number';
  placeholder?: string;
  help?: string;
  required?: boolean;
}

export interface ProviderInfo {
  title: string;
  description: string;
  icon: ProviderIcon;
  fields?: FieldConfig[];
  connectionFields?: FieldConfig[];
  isAutoDiscovery?: boolean;
  discoveryHelp?: string;
}

const ICON_MAP: Record<string, ProviderIcon> = {
  'hard-drive': HardDrive,
  speaker: Speaker,
  cast: Cast,
  youtube: YoutubeIcon,
  spotify: SpotifyIcon,
  soundcloud: SoundCloudIcon,
  bandcamp: BandcampIcon,
};

function mapSchemaTypeToFieldType(schema: ConfigSchemaItem): FieldConfig['type'] {
  if (schema.type === 'boolean') {
    return 'checkbox';
  }

  if (schema.type === 'secret') {
    return 'password';
  }

  if (schema.type === 'textarea' || schema.type === 'string-list') {
    return 'textarea';
  }

  if (schema.type === 'number') {
    return 'number';
  }

  return 'text';
}

function resolveI18n(t: TFunction, key: string, fallback: string | undefined): string {
  const translated = t(key, { defaultValue: '' });
  if (translated && translated !== key && translated !== '') {
    return translated;
  }

  return fallback ?? '';
}

function buildFieldsFromSchema(t: TFunction, manifest: PluginManifest, schema: ConfigSchemaItem[]): FieldConfig[] {
  return schema.map((item) => ({
    key: item.name,
    label: resolveI18n(t, `ProviderCard.${manifest.id}.fields.${item.name}.label`, item.label),
    type: mapSchemaTypeToFieldType(item),
    placeholder: resolveI18n(t, `ProviderCard.${manifest.id}.fields.${item.name}.placeholder`, item.placeholder) || undefined,
    help: resolveI18n(t, `ProviderCard.${manifest.id}.fields.${item.name}.help`, item.description) || undefined,
    required: item.required,
  }));
}

// react-i18next hands every component its own `t`, so the language is the only stable key.
const providerInfoCache = new WeakMap<PluginManifest[], Map<string, Record<string, ProviderInfo>>>();

export function getProviderInfoFromManifests(t: TFunction, manifests: PluginManifest[]): Record<string, ProviderInfo> {
  let byLanguage = providerInfoCache.get(manifests);
  if (!byLanguage) {
    byLanguage = new Map();
    providerInfoCache.set(manifests, byLanguage);
  }

  const cached = byLanguage.get(i18n.language);
  if (cached) {
    return cached;
  }

  const result: Record<string, ProviderInfo> = {};
  for (const manifest of manifests) {
    const isDevice = manifest.features.includes('device');
    result[manifest.id] = {
      title: resolveI18n(t, `ProviderCard.${manifest.id}.title`, manifest.name),
      description: resolveI18n(t, `ProviderCard.${manifest.id}.description`, manifest.description),
      icon: (manifest.icon ? ICON_MAP[manifest.icon] : undefined) ?? (isDevice ? Speaker : Music2),
      fields: manifest.configSchema ? buildFieldsFromSchema(t, manifest, manifest.configSchema) : [],
      connectionFields: manifest.connectionSchema ? buildFieldsFromSchema(t, manifest, manifest.connectionSchema) : undefined,
      isAutoDiscovery: isDevice && !manifest.configSchema?.length && !manifest.connectionSchema?.length,
      discoveryHelp: isDevice ? resolveI18n(t, `ProviderCard.${manifest.id}.discoveryHelp`, undefined) : undefined,
    };
  }

  byLanguage.set(i18n.language, result);
  return result;
}
