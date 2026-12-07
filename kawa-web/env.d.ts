/**
 * The environment variables this project reads.
 *
 * Declaring them keeps `process.env.X` legal under
 * `noPropertyAccessFromIndexSignature`, and dot access matters: Next only
 * inlines NEXT_PUBLIC_* into the browser bundle when it is written that way,
 * so `process.env['NEXT_PUBLIC_API_BASE_URL']` would silently be undefined.
 */
declare namespace NodeJS {
  interface ProcessEnv {
    /** Where the API lives. Empty or unset means same-origin. */
    readonly NEXT_PUBLIC_API_BASE_URL?: string;
    /**
     * The address phones use to reach this server, e.g. http://192.168.1.121:8080, for the QR code that
     * installs the app. Unset means the address this page was opened at; it can also be typed on the page.
     */
    readonly NEXT_PUBLIC_PUBLIC_URL?: string;
    /** What `next dev` proxies /api to. Defaults to http://localhost:8080. */
    readonly KAWAA_API_TARGET?: string;
  }
}
