import { useEffect, useState } from 'react';
import { pb } from '@/lib/pocketbase';

export const OIDC_PROVIDER = 'oidc';

/** The display name of the OIDC provider the server offers, or null when it offers none. */
export function useOidcProvider(): string | null {
  const [displayName, setDisplayName] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    pb.collection('users')
      .listAuthMethods({ requestKey: null })
      .then((methods) => {
        const provider = methods.oauth2.enabled ? methods.oauth2.providers.find((candidate) => candidate.name === OIDC_PROVIDER) : undefined;
        if (!cancelled && provider) {
          setDisplayName(provider.displayName);
        }
      })
      .catch(() => undefined);

    return () => {
      cancelled = true;
    };
  }, []);

  return displayName;
}
