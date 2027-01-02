import { askMelodyClient } from '@/clients/ask-melody.client';
import { isStandaloneClient } from '@/lib/client-target';
import { pb } from '@/lib/pocketbase';

export const openRouterURL = 'https://openrouter.ai/api/v1';
export const canConnectOpenRouter = !isStandaloneClient && window.isSecureContext && (location.protocol === 'https:' || ['localhost', '127.0.0.1', '[::1]'].includes(location.hostname));

function base64url(bytes: Uint8Array) {
  return btoa(String.fromCharCode(...bytes))
    .replace(/\+/g, '-')
    .replace(/\//g, '_')
    .replace(/=+$/, '');
}

function authorizationChannel(attempt: string) {
  return new BroadcastChannel(`ask-melody:openrouter:${attempt}`);
}

export async function startOpenRouter(popup: Window, signal: AbortSignal, onAuthorized: () => void) {
  popup.opener = null;
  const user = pb.authStore.record?.id;
  const state = crypto.randomUUID();
  const callback = new URL('/admin/settings', location.origin);
  const attempt = crypto.randomUUID();
  callback.searchParams.set('openrouter', attempt);
  const channel = authorizationChannel(attempt);
  try {
    const { revision } = await askMelodyClient.status(signal);
    const codeVerifier = base64url(crypto.getRandomValues(new Uint8Array(32)));
    const hash = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(codeVerifier));
    signal.throwIfAborted();
    const url = new URL('https://openrouter.ai/auth');
    url.search = new URLSearchParams({
      callback_url: callback.href,
      code_challenge_method: 'S256',
      code_challenge: base64url(new Uint8Array(hash)),
      key_label: 'Melody Manager',
      state,
    }).toString();
    const pending = AbortSignal.any([signal, AbortSignal.timeout(600_000)]);
    const response = await new Promise<URLSearchParams>((resolve, reject) => {
      const cancel = () => reject(pending.reason);
      pending.addEventListener('abort', cancel, { once: true });
      channel.onmessage = ({ data }) => {
        pending.removeEventListener('abort', cancel);
        resolve(new URLSearchParams(data));
      };
      popup.location.replace(url.href);
    });
    signal.throwIfAborted();
    const code = response.get('code');
    if (!code || response.has('error') || response.get('state') !== state || pb.authStore.record?.id !== user) {
      throw new Error('Invalid OpenRouter callback');
    }
    onAuthorized();
    return askMelodyClient.connectOpenRouter({ code, codeVerifier, revision }, signal);
  } finally {
    channel.close();
    popup.close();
  }
}

export function finishOpenRouter(attempt: string, params: URLSearchParams) {
  const channel = authorizationChannel(attempt);
  channel.postMessage(params.toString());
  channel.close();
  window.close();
}
