import type { NextConfig } from 'next';

/**
 * The dashboard is a static site: every page is a client component, the session
 * lives in the browser, and all data comes from the Kawaa API. `output:
 * 'export'` therefore builds plain files into `out/`, which Nginx serves next
 * to the API in production, exactly as the Angular build did. Drop that line
 * (and the `serve` script) if this ever needs Server Components, route handlers
 * or middleware.
 */
const API_TARGET = process.env.KAWAA_API_TARGET ?? 'http://localhost:8080';

const isDevelopment = process.env.NODE_ENV === 'development';

const nextConfig: NextConfig = {
  output: 'export',
  reactStrictMode: true,
  // This repo documents itself in CLAUDE.md; `next dev` would otherwise keep
  // re-creating an AGENTS.md next to it.
  agentRules: false,
  // A static export has no image optimizer to call at runtime.
  images: { unoptimized: true },

  /**
   * In development the browser and the API share an origin, so no CORS
   * configuration is needed. Rewrites do not apply to an export, so the key is
   * left out entirely in production — where Nginx routes /api to the API
   * itself — rather than returning an empty list, which Next still warns about.
   */
  ...(isDevelopment
    ? {
        rewrites: async () => [{ source: '/api/:path*', destination: `${API_TARGET}/api/:path*` }],
      }
    : {}),
};

export default nextConfig;
