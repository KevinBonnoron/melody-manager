/** The origin normalised when it is an http(s) URL with a host, else null: a link must never be built from anything else. */
export function httpOrigin(origin: string | undefined): string | null {
  if (!origin) {
    return null;
  }
  try {
    const parsed = new URL(origin);
    return (parsed.protocol === 'http:' || parsed.protocol === 'https:') && parsed.hostname !== '' ? parsed.toString() : null;
  } catch {
    return null;
  }
}
