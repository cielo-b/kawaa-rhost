import { describe, expect, it } from 'vitest';

import {
  apkProblem,
  MAX_APK_BYTES,
  apkUrl,
  formatSize,
  isLocalAddress,
  serverAddress,
  serverBase,
} from './app-download';

describe('a server address as typed', () => {
  it('accepts an IP or a name, with or without the scheme, port or a trailing path', () => {
    expect(serverAddress('192.168.1.121:8080')).toBe('http://192.168.1.121:8080');
    expect(serverAddress(' http://192.168.1.121:8080/ ')).toBe('http://192.168.1.121:8080');
    expect(serverAddress('https://kawaa.example.org/api/v1')).toBe('https://kawaa.example.org');
    expect(serverAddress('kawaa.example.org')).toBe('http://kawaa.example.org');
  });

  it('refuses what is not an address', () => {
    for (const bad of ['', '   ', 'two words', 'ftp://host', 'http://'])
      expect([bad, serverAddress(bad)]).toEqual([bad, null]);
  });
});

describe('where phones should look', () => {
  const origin = 'http://localhost:3000';

  it('prefers what was typed, then the deployment’s address, then the API, then this page', () => {
    expect(
      serverBase({
        typed: '192.168.1.121:8080',
        publicUrl: 'https://a.org',
        apiBase: 'https://b.org',
        origin,
      }),
    ).toBe('http://192.168.1.121:8080');
    expect(serverBase({ publicUrl: 'https://a.org/', apiBase: 'https://b.org', origin })).toBe(
      'https://a.org',
    );
    expect(serverBase({ apiBase: 'https://b.org/', origin })).toBe('https://b.org');
    expect(serverBase({ origin: 'https://kawaa.example.org/' })).toBe('https://kawaa.example.org');
  });

  it('ignores something typed that is not an address', () => {
    expect(serverBase({ typed: 'two words', origin })).toBe(origin);
  });

  it('is the app on that server', () => {
    expect(apkUrl('http://192.168.1.121:8080')).toBe(
      'http://192.168.1.121:8080/api/v1/app/android',
    );
    expect(apkUrl('https://kawaa.example.org/')).toBe(
      'https://kawaa.example.org/api/v1/app/android',
    );
  });
});

describe('an address that only works on this computer', () => {
  it('is spotted', () => {
    for (const a of [
      'http://localhost:3000/x',
      'http://127.0.0.1:8080',
      'http://[::1]:3000',
      'http://mac.local:3000',
    ])
      expect([a, isLocalAddress(a)]).toEqual([a, true]);
    for (const a of ['https://kawaa.example.org', 'http://192.168.1.121:8080', 'not a url'])
      expect([a, isLocalAddress(a)]).toEqual([a, false]);
  });
});

describe('the size of the app', () => {
  it('reads like a download screen', () => {
    expect(formatSize(130_242_706)).toBe('124.2 MB');
    expect(formatSize(2 * 1024 * 1024)).toBe('2.0 MB');
    expect(formatSize(300 * 1024)).toBe('300 KB');
    expect(formatSize(10)).toBe('1 KB');
    expect(formatSize(-1)).toBe('');
  });
});

describe('choosing a build to upload', () => {
  it('takes an .apk of a sensible size and says why not otherwise', () => {
    expect(apkProblem({ name: 'app-release.APK', size: 130_000_000 })).toBeNull();
    expect(apkProblem({ name: 'app.zip', size: 10 })).toMatch(/\.apk/);
    expect(apkProblem({ name: 'app.apk', size: 0 })).toMatch(/empty/);
    expect(apkProblem({ name: 'app.apk', size: MAX_APK_BYTES + 1 })).toMatch(/larger/);
  });
});
