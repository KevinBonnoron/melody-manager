import { universalClient, withMethods } from 'universal-client';
import { withHttpDelegate } from '@/lib/client';
import { config } from '@/lib/config';

export interface AskProvider {
  configured: boolean;
  revision: string;
}

export interface AskSettings {
  baseUrl: string;
  model: string;
  hasKey: boolean;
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

type Endpoint = { enabled: true; baseUrl: string; apiKey?: string };
type Connection = Endpoint & { model: string };

export const askMelodyClient = universalClient(
  withHttpDelegate(config.server.url),
  withMethods(({ http }) => ({
    status: (signal?: AbortSignal) => http.get<AskProvider>('/ask-melody', { signal }),
    settings: () => http.get<AskSettings>('/ask-melody/settings'),
    connectOpenRouter: (body: { code: string; codeVerifier: string; revision: string }) => http.post<AskSettings>('/ask-melody/settings/openrouter', body),
    updateSettings: (body: { enabled: false } | Connection) => http.put<AskSettings>('/ask-melody/settings', body),
    testConnection: (body: Connection, signal: AbortSignal) => http.post<{ success: true }>('/ask-melody/settings/test', body, { signal }),
    listModels: (body: Endpoint, signal: AbortSignal) => http.post<{ models: string[] }>('/ask-melody/settings/models', body, { signal }),
    ask: (body: { revision: string; prompt: string; context?: string; libraryAccess: 'allow' | 'ask' | 'off' }, signal: AbortSignal) =>
      http.post<{ blocks: unknown[]; context: string; activity?: { search: LibrarySearch; total: number }[] } | { requestLibraryAccess: true }>('/ask-melody', { ...body, client: 'web' }, { signal }),
  })),
);
