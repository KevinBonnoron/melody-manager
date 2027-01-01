import type { PluginManifest } from '@/shared';
import { canImportResult, canImportSource, canSearchSource, getSourceStatus, isSourceInUse, isUserConnectable } from './source-status';
import { describe, expect, it } from 'bun:test';

const manifest = (over: Partial<PluginManifest>): PluginManifest => ({ id: 'x', name: 'X', scope: 'personal', entry: '', features: [], ...over }) as PluginManifest;

describe('source status', () => {
  const local = manifest({ id: 'local', scope: 'public', unavailable: { stream: ['path'] } });
  const localSet = manifest({ id: 'local', scope: 'public' });
  const spotify = manifest({ id: 'spotify', userConnectable: true, unavailable: { search: ['clientId'] } });
  const youtube = manifest({ id: 'youtube', userConnectable: true });

  it('keeps an unconfigured server source out of the active list', () => {
    expect(getSourceStatus('local', [local], new Set(), false)).toBe('unconfigured');
    expect(isSourceInUse('unconfigured')).toBe(false);
  });

  it('treats a configured server source as in use', () => {
    expect(getSourceStatus('local', [localSet], new Set(), false)).toBe('server');
  });

  it('still counts an unconfigured source that feeds the library', () => {
    expect(getSourceStatus('local', [local], new Set(), true)).toBe('server');
  });

  it('does not offer connecting until the server holds its credentials', () => {
    expect(isUserConnectable('spotify', [spotify])).toBe(false);
    expect(isUserConnectable('youtube', [youtube])).toBe(true);
    expect(isUserConnectable('local', [localSet])).toBe(false);
  });

  it('offers imports by result type, not by what a source can search', () => {
    const manifests = [manifest({ id: 'spotify', features: ['search', 'import'], searchTypes: ['track', 'album', 'artist', 'playlist'], importTypes: ['track'] }), manifest({ id: 'bandcamp', features: ['search', 'import'], importTypes: ['track', 'album', 'artist'] })];

    expect(canImportResult({ provider: 'spotify', type: 'track' }, manifests)).toBe(true);
    for (const type of ['album', 'artist', 'playlist'] as const) {
      expect(canImportResult({ provider: 'spotify', type }, manifests)).toBe(false);
    }
    expect(canImportResult({ provider: 'bandcamp', type: 'album' }, manifests)).toBe(true);
  });

  it('withholds Add for missing, search-only or unavailable import capabilities', () => {
    const result = { provider: 'x', type: 'track' } as const;

    expect(canImportResult(result, [])).toBe(false);
    expect(canImportResult(result, [manifest({ features: ['search'], importTypes: ['track'] })])).toBe(false);
    expect(canImportResult(result, [manifest({ features: ['search', 'import'] })])).toBe(false);
    expect(canImportResult(result, [manifest({ features: ['search', 'import'], importTypes: ['track'], unavailable: { import: ['clientId'] } })])).toBe(false);
    expect(canImportResult(result, [manifest({ features: ['search', 'import'], importTypes: ['track'], unavailable: { download: ['path'] } })])).toBe(true);
  });

  it('searches and imports only with configured or linked sources', () => {
    const soundcloud = manifest({ id: 'soundcloud', features: ['search', 'import'], userConnectable: true });
    const searchableYoutube = manifest({ id: 'youtube', features: ['search'], userConnectable: true });

    expect(canSearchSource('soundcloud', [soundcloud], 'unlinked')).toBe(false);
    expect(canSearchSource('soundcloud', [soundcloud], 'active')).toBe(false);
    expect(canSearchSource('soundcloud', [soundcloud], 'linked')).toBe(true);
    expect(canSearchSource('youtube', [searchableYoutube], 'unlinked')).toBe(false);
    expect(canSearchSource('youtube', [searchableYoutube], 'linked')).toBe(true);
    expect(canSearchSource('local', [localSet], 'server')).toBe(true);
    expect(canSearchSource('local', [local], 'unconfigured')).toBe(false);
    expect(canImportSource('soundcloud', [soundcloud], 'active')).toBe(false);
    expect(canImportSource('soundcloud', [soundcloud], 'linked')).toBe(true);
  });
});
