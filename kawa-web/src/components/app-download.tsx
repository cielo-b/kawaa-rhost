'use client';

import QRCode from 'qrcode';
import { useState } from 'react';

import { LinkButton } from '@/components/ui/button';
import { Banner, Card, Loading, Tag } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { apkUrl, formatSize, isLocalAddress, serverAddress, serverBase } from '@/lib/app-download';
import type { AppDownload } from '@/lib/models';
import { useResource } from '@/lib/resource';

const SAVED = 'kawaa.appAddress';

/** The server address typed on this computer before, if any. */
function savedAddress(): string {
  try {
    return typeof window === 'undefined' ? '' : (window.localStorage.getItem(SAVED) ?? '');
  } catch {
    return '';
  }
}

/**
 * Install the Android app by pointing the phone's camera at a QR code: the code holds the address of the
 * file on this server, so the phone downloads it from here. Nobody needs to sign in to get it.
 */
export function AppDownloadCard() {
  // The address phones use: typed here (and remembered on this computer), else the deployment's, else this page's.
  const [typed, setTyped] = useState(savedAddress);
  const where =
    typeof window === 'undefined'
      ? ''
      : apkUrl(
          serverBase({
            typed,
            publicUrl: process.env.NEXT_PUBLIC_PUBLIC_URL,
            apiBase: process.env.NEXT_PUBLIC_API_BASE_URL,
            origin: window.location.origin,
          }),
        );
  const change = (value: string) => {
    setTyped(value);
    try {
      window.localStorage.setItem(SAVED, value);
    } catch {
      // Private browsing: it works, it is just not remembered.
    }
  };
  const info = useResource<AppDownload | null>(() => api.get<AppDownload>('/app/android/info'), null, []);
  const qr = useResource<string>(
    () => (where ? QRCode.toString(where, { type: 'svg', margin: 2, errorCorrectionLevel: 'M', width: 240 }) : Promise.resolve('')),
    '',
    [where],
  );

  if (info.isLoading && !info.value) return <Loading />;
  const app = info.value;

  if (!app?.available) {
    return (
      <Card heading="Kawaa for Android">
        <Banner kind="warn">
          {info.error
            ? 'Could not check whether the app is ready. Check the connection and reload the page.'
            : 'The app is not on this server yet. Ask whoever looks after the server to put it there, then reload this page.'}
        </Banner>
      </Card>
    );
  }

  return (
    <div className="grid gap-5 lg:grid-cols-[auto_1fr]">
      <Card heading="Scan to install">
        <div className="flex flex-col items-center gap-3">
          {qr.value ? (
            <div
              role="img"
              aria-label="QR code for downloading the Kawaa app"
              className="size-60 rounded-field border border-line bg-white p-1 [&>svg]:size-full"
              // The code is drawn by the qrcode library from this page's own address; nothing typed by anybody.
              dangerouslySetInnerHTML={{ __html: qr.value }}
            />
          ) : (
            <div className="size-60 rounded-field border border-line" />
          )}
          <p className="max-w-60 text-center text-sm text-muted">Open the camera on the phone and point it at the code.</p>
          <LinkButton href={where} block>
            Download the app
          </LinkButton>
          <p className="max-w-60 text-center text-xs break-all text-muted">{where}</p>
        </div>
      </Card>

      <div className="grid content-start gap-5">
        <Card heading="Address phones use">
          <label htmlFor="app-address" className="mb-1.5 block text-sm font-semibold text-ink">
            Server address
          </label>
          <input
            id="app-address"
            value={typed}
            onChange={(e) => change(e.target.value)}
            placeholder="192.168.1.121:8080"
            inputMode="url"
            autoCapitalize="none"
            autoCorrect="off"
            spellCheck={false}
            suppressHydrationWarning
            className="w-full rounded-field border border-line bg-white px-3 py-2.5 text-[15px] text-ink outline-none focus:border-brand"
          />
          <p className="mt-1.5 text-xs text-muted">
            The server&apos;s IP address (or name) as a phone on the same Wi-Fi or network sees it, with the port if it has
            one, such as 192.168.1.121:8080. Leave it empty to use this page&apos;s own address. Remembered on this computer.
          </p>
          {typed.trim() && !serverAddress(typed) ? (
            <p className="mt-2 text-sm font-medium text-danger" role="alert">
              That is not an address. Write it like 192.168.1.121:8080.
            </p>
          ) : null}
          {isLocalAddress(where) ? (
            <div className="mt-3">
              <Banner kind="warn">
                The code now points at this computer ({new URL(where).hostname}), which a phone cannot reach. Type the
                server&apos;s IP address above, then scan the new code.
              </Banner>
            </div>
          ) : null}
        </Card>
        <Card heading="Install on the phone">
          <ol className="list-decimal space-y-2 pl-5 text-sm text-ink">
            <li>Scan the code, or open the address above in the phone&apos;s browser.</li>
            <li>Download the file. It is {formatSize(app.size_bytes)}, so use Wi-Fi or enough data.</li>
            <li>Open the downloaded file. If the phone asks, allow installing from this browser.</li>
            <li>Tap Install, then open Kawaa and sign in with your phone number and password.</li>
          </ol>
          <p className="mt-3 text-sm text-muted">
            The first sign-in and the first sync need internet. After that the app works without it and sends
            everything when it is online again.
          </p>
        </Card>
        <Card heading="This version">
          <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-sm">
            <dt className="text-muted">Updated</dt>
            <dd className="text-ink">{app.updated_at ? new Date(app.updated_at).toLocaleString() : ''}</dd>
            <dt className="text-muted">Size</dt>
            <dd className="text-ink">{formatSize(app.size_bytes)}</dd>
            <dt className="text-muted">Checksum</dt>
            <dd className="font-mono text-xs break-all text-ink">{app.sha256}</dd>
          </dl>
          <p className="mt-3 text-xs text-muted">
            <Tag kind="info">Android</Tag> The checksum (SHA-256) lets an administrator check that the file on the
            phone is the one on the server. To update, install the new file over the old one: nothing on the phone is lost.
          </p>
        </Card>
      </div>
    </div>
  );
}
