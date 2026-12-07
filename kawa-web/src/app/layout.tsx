import type { Metadata, Viewport } from 'next';

import { Toaster } from '@/components/ui/toaster';
import { SessionProvider } from '@/lib/session';
import './globals.css';

export const metadata: Metadata = {
  title: 'Kawaa',
  description: 'Dashboard for the Kawaa coffee supply chain platform.',
};

export const viewport: Viewport = {
  width: 'device-width',
  initialScale: 1,
};

/**
 * The session lives in the browser (see lib/tokens.ts), so the provider is the
 * one client component every page sits inside.
 */
export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en">
      <body>
        <SessionProvider>{children}</SessionProvider>
        <Toaster />
      </body>
    </html>
  );
}
