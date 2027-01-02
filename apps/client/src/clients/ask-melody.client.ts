import { universalClient, withMethods } from 'universal-client';
import { withHttpDelegate } from '@/lib/client';
import { config } from '@/lib/config';

export interface AskProvider {
  configured: boolean;
  revision: string;
}

export interface AskSettings {
  enabled: boolean;
  baseUrl: string;
  model: string;
  hasKey: boolean;
  nativeTools?: boolean;
}

export interface LibrarySearch {
  query?: string;
  artist?: string;
  album?: string;
  genre?: string;
  fromYear?: number;
  toYear?: number;
  offset?: number;
}

type Endpoint = { enabled: boolean; baseUrl: string; apiKey?: string };
type Connection = Endpoint & { model: string; nativeTools?: boolean };

export const askMelodyClient = universalClient(
  withHttpDelegate(config.server.url),
  withMethods(({ http }) => ({
    status: (signal?: AbortSignal) => http.get<AskProvider>('/ask-melody', { signal }),
    settings: (signal: AbortSignal) => http.get<AskSettings>('/ask-melody/settings', { signal }),
    connectOpenRouter: (body: { code: string; codeVerifier: string; revision: string }, signal: AbortSignal) => http.post<AskSettings>('/ask-melody/settings/openrouter', body, { signal }),
    updateSettings: (body: { enabled: boolean } | Connection) => http.put<AskSettings>('/ask-melody/settings', body),
    deleteSettings: () => http.delete('/ask-melody/settings'),
    testConnection: (body: Connection, signal: AbortSignal) => http.post<{ success: true; nativeTools: boolean }>('/ask-melody/settings/test', body, { signal }),
    listModels: (body: Endpoint, signal: AbortSignal) => http.post<{ models: string[] }>('/ask-melody/settings/models', body, { signal }),
    ask: (body: { revision: string; prompt: string; context?: string }, signal: AbortSignal) => http.post<{ blocks: unknown[]; context: string; activity?: { search: LibrarySearch; total: number }[] }>('/ask-melody', { ...body, client: 'web' }, { signal }),
  })),
);
