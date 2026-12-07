/**
 * Installing the Android app by scanning a QR code: where the file is, and how to say how big it is.
 * Pure, so the page that uses it can be thought about without a browser.
 */

/**
 * A server address as somebody types it: "192.168.1.121:8080", "http://192.168.1.121:8080/" or
 * "https://kawaa.example.org/api" all name a server. Gives its base (scheme and host), or null if it is not one.
 */
export function serverAddress(raw: string): string | null {
  let text = raw.trim();
  if (!text) return null;
  if (!/^[a-z][a-z0-9+.-]*:\/\//i.test(text)) text = `http://${text}`;
  try {
    const url = new URL(text);
    if (url.protocol !== 'http:' && url.protocol !== 'https:') return null;
    if (!url.hostname || /\s/.test(raw.trim())) return null;
    return url.origin;
  } catch {
    return null;
  }
}

/**
 * Where phones should look for the server: what was typed on the page, else the address set for this
 * deployment, else the API the dashboard is pointed at, else the address the page was opened at.
 */
export function serverBase(c: {
  typed?: string;
  publicUrl?: string;
  apiBase?: string;
  origin: string;
}): string {
  return (
    serverAddress(c.typed ?? '') ??
    serverAddress(c.publicUrl ?? '') ??
    serverAddress(c.apiBase ?? '') ??
    c.origin.replace(/\/+$/, '')
  );
}

/** The address the QR code holds: the app, on that server. */
export function apkUrl(base: string): string {
  return `${base.replace(/\/+$/, '')}/api/v1/app/android`;
}

/** 129.4 MB, as a phone's own download screen would say it. */
export function formatSize(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '';
  if (bytes < 1024 * 1024) return `${Math.max(1, Math.round(bytes / 1024))} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

/**
 * Whether an address only works on this computer. A phone that scans a QR code holding
 * "localhost" looks for the app on itself, so the page warns before anybody prints it.
 */
export function isLocalAddress(address: string): boolean {
  try {
    const host = new URL(address).hostname;
    return (
      host === 'localhost' ||
      host === '127.0.0.1' ||
      host === '::1' ||
      host === '[::1]' ||
      host.endsWith('.local')
    );
  } catch {
    return false;
  }
}

/** The largest build the server takes. */
export const MAX_APK_BYTES = 300 * 1024 * 1024;

export const APK_TYPE = 'application/vnd.android.package-archive';

/** Why a chosen file will not be sent, or null. The server checks what is inside it. */
export function apkProblem(file: { name: string; size: number }): string | null {
  if (!file.name.toLowerCase().endsWith('.apk'))
    return 'Choose an Android app file, ending in .apk.';
  if (file.size === 0) return 'This file is empty.';
  if (file.size > MAX_APK_BYTES) return `This file is larger than ${formatSize(MAX_APK_BYTES)}.`;
  return null;
}
