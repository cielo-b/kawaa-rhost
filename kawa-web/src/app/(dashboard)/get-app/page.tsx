'use client';

import { AppDownloadCard } from '@/components/app-download';
import { PageHeader } from '@/components/ui/layout';

/** For whoever sets up a phone for an agent or a receptionist: scan, download, install. */
export default function GetAppPage() {
  return (
    <>
      <PageHeader
        title="Get the app"
        subtitle="The Kawaa app for field agents, transporters and the people who weigh at the washing station."
      />
      <AppDownloadCard />
    </>
  );
}
