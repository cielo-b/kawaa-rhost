'use client';

import { Guard } from '@/components/guards';
import { LinkButton } from '@/components/ui/button';
import { Banner, Card, Loading, PageHeader } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { formatSize } from '@/lib/app-download';
import type { AppDownload } from '@/lib/models';
import { useResource } from '@/lib/resource';
import { UploadForm } from './upload-form';

export default function AppReleasePage() {
  return (
    <Guard systemAdmin>
      <AppRelease />
    </Guard>
  );
}

/** The build of the Android app that phones are offered, and putting a newer one in its place. */
function AppRelease() {
  const info = useResource<AppDownload | null>(
    () => api.get<AppDownload>('/app/android/info'),
    null,
    [],
  );
  const app = info.value;

  return (
    <>
      <PageHeader
        title="Phone app"
        subtitle="The Android app that every cooperative's phones download from this server."
      >
        <LinkButton href="/get-app" variant="secondary">
          QR code and install steps
        </LinkButton>
      </PageHeader>

      <div className="flex max-w-2xl flex-col gap-5">
        <Card heading="On the server now">
          {info.isLoading && !app ? (
            <Loading label="Loading…" />
          ) : info.error ? (
            <Banner kind="danger">
              Could not check what is on the server. Check the connection and reload the page.
            </Banner>
          ) : !app?.available ? (
            <Banner kind="warn">
              No app has been uploaded, so phones have nothing to download.
            </Banner>
          ) : (
            <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-sm">
              <dt className="text-muted">Uploaded</dt>
              <dd className="text-ink">
                {app.updated_at ? new Date(app.updated_at).toLocaleString() : ''}
              </dd>
              <dt className="text-muted">Size</dt>
              <dd className="text-ink">{formatSize(app.size_bytes)}</dd>
              <dt className="text-muted">Checksum (SHA-256)</dt>
              <dd className="font-mono text-xs break-all text-ink">{app.sha256}</dd>
            </dl>
          )}
        </Card>

        <UploadForm replacing={app?.available === true} onUploaded={info.reload} />
      </div>
    </>
  );
}
