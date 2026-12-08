import { httpOrigin } from './http-origin';
import { describe, expect, it } from 'bun:test';

describe('httpOrigin', () => {
  it('keeps an http(s) URL', () => {
    expect(httpOrigin('https://example.com/watch?v=1')).toBe('https://example.com/watch?v=1');
    expect(httpOrigin('http://example.com')).toBe('http://example.com/');
  });

  it('rejects an origin without a host, which would crash the link label', () => {
    expect(httpOrigin('https://')).toBeNull();
    expect(httpOrigin('https:///')).toBeNull();
    expect(httpOrigin('http:')).toBeNull();
  });

  it('rejects other schemes, malformed values and nothing', () => {
    expect(httpOrigin('javascript:alert(1)')).toBeNull();
    expect(httpOrigin('ftp://example.com')).toBeNull();
    expect(httpOrigin('not a url')).toBeNull();
    expect(httpOrigin('')).toBeNull();
    expect(httpOrigin(undefined)).toBeNull();
  });
});
