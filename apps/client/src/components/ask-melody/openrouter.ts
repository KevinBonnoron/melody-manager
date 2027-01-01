import { askMelodyClient } from '@/clients/ask-melody.client';
import { isStandaloneClient } from '@/lib/client-target';
import { config } from '@/lib/config';
import { pb } from '@/lib/pocketbase';

export const openRouterURL = 'https://openrouter.ai/api/v1';
export const canConnectOpenRouter = !isStandaloneClient && window.isSecureContext && (location.protocol === 'https:' || ['localhost', '127.0.0.1', '[::1]'].includes(location.hostname));
const pendingKey = 'ask-melody:openrouter';

function base64url(bytes: Uint8Array) {
  return btoa(String.fromCharCode(...bytes))
    .replace(/\+/g, '-')
    .replace(/\//g, '_')
    .replace(/=+$/, '');
}

export async function startOpenRouter() {
  const { revision } = await askMelodyClient.status();
  const codeVerifier = base64url(crypto.getRandomValues(new Uint8Array(32)));
  const hash = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(codeVerifier));
  const state = crypto.randomUUID();
  const url = new URL('https://openrouter.ai/auth');
  url.search = new URLSearchParams({
    callback_url: new URL('/admin/settings', location.origin).href,
    code_challenge_method: 'S256',
    code_challenge: base64url(new Uint8Array(hash)),
    key_label: 'Melody Manager',
    state,
  }).toString();
  sessionStorage.setItem(pendingKey, JSON.stringify({ state, codeVerifier, revision, user: pb.authStore.record?.id, server: config.server.url, expires: Date.now() + 600_000 }));
  return url.href;
}

export async function finishOpenRouter(params: URLSearchParams) {
  const pending = sessionStorage.getItem(pendingKey);
  sessionStorage.removeItem(pendingKey);
  const flow = pending && JSON.parse(pending);
  const code = params.get('code');
  if (!code || params.has('error') || !flow || flow.state !== params.get('state') || flow.user !== pb.authStore.record?.id || flow.server !== config.server.url || flow.expires <= Date.now()) {
    throw new Error('Invalid OpenRouter callback');
  }
  await askMelodyClient.connectOpenRouter({ code, codeVerifier: flow.codeVerifier, revision: flow.revision });
  window.dispatchEvent(new Event('ask-melody-settings'));
}
