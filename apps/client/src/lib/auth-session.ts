import { getTokenPayload } from 'pocketbase';
import { pb } from '@/lib/pocketbase';

export function currentSessionID(): string {
  const sid = getTokenPayload(pb.authStore.token).sid;
  return typeof sid === 'string' ? sid : '';
}

export async function revokeSession(id: string): Promise<void> {
  await pb.send(`/api/sessions/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

// Deleting the current session also revokes this page's event stream, whose notice can
// arrive before the DELETE's own response. Navigating on it would abort that request, so
// the notice waits: a sign-out that succeeds navigates on its own, one that fails acts on it.
let signingOut = false;
let revokedWhileSigningOut = false;

export async function signOutSession(): Promise<void> {
  signingOut = true;
  revokedWhileSigningOut = false;
  try {
    await pb.send('/api/sessions/current', {
      method: 'DELETE',
      requestKey: null,
      signal: AbortSignal.timeout(5000),
    });
  } catch (error) {
    signingOut = false;
    if (revokedWhileSigningOut) {
      handleRevokedSession();
    }
    throw error;
  } finally {
    signingOut = false;
  }
}

export function handleRevokedSession() {
  if (signingOut) {
    revokedWhileSigningOut = true;
    return;
  }
  if (!pb.authStore.token) {
    return;
  }
  pb.authStore.clear();
  if (window.location.pathname !== '/login') {
    window.location.replace('/login');
  }
}

// Native PocketBase calls and universal-client calls use different transports.
// This hook covers the former; withHttpDelegate covers the latter.
export function installSessionRevocation() {
  pb.afterSend = (response, data) => {
    if (response.status === 401) {
      handleRevokedSession();
    }
    return data;
  };
}
