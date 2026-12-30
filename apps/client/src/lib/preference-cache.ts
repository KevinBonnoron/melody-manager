import { pb } from '@/lib/pocketbase';

function account() {
  return pb.authStore.isValid ? pb.authStore.record?.id : undefined;
}

export function readPreference(key: string, legacyDefault?: string) {
  try {
    const id = account();
    const owner = localStorage.getItem(`${key}:owner`);
    if (id && owner && owner !== id) {
      return null;
    }
    const value = localStorage.getItem(key);
    return !owner && value === legacyDefault ? null : value;
  } catch {
    return null;
  }
}

export function writePreference(key: string, value: string | null) {
  try {
    const ownerKey = `${key}:owner`;
    const id = value === null ? undefined : account();
    const previous = localStorage.getItem(ownerKey);
    // Never relabel another user's value if a subsequent write fails.
    if (value === null || (previous && previous !== id)) {
      localStorage.removeItem(key);
    }
    if (id) {
      localStorage.setItem(ownerKey, id);
    } else {
      localStorage.removeItem(ownerKey);
    }
    if (value !== null) {
      localStorage.setItem(key, value);
    }
  } catch {
    // The first-frame cache is optional even when the browser is out of space.
  }
}
