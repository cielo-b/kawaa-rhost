You are an expert in TypeScript, React and Next.js, and scalable web application development. You
write functional, maintainable, performant, and accessible code following React, Next.js and
TypeScript best practices.

## This Next.js is newer than your training data

This project is on Next.js 16 with the App Router, React 19 and Tailwind 4. APIs and conventions
may differ from what you remember. The installed version's own documentation is in
`node_modules/next/dist/docs/` — read the relevant guide there before reaching for an API you are
unsure about, and heed deprecation notices. `next lint` no longer exists; lint with `eslint .`.

## API types are generated — never hand-write them

`src/lib/api-types.ts` is generated from the backend's OpenAPI contract by
`pnpm run codegen`, which reads `../kawaa/api/openapi.yaml` (override with `KAWAA_OPENAPI`). Do not
edit it, and do not import from it directly.

Import from `src/lib/models.ts`, which aliases the generated schemas to short names and holds the
two things the contract does not give: shapes it states inline per endpoint (`Page<T>`,
`LoginResult`), and the display-label constants.

`pnpm run verify-contract` checks the spec against the Go structs that serialise it, and fails if
the contract promises a field the API never sends. Run it after changing either side.

If the API's shape is wrong in the types, fix `api/openapi.yaml` in the backend repo and regenerate.
Do not patch around it here — a hand-written type that disagrees with the contract is how
`Role.organization_id` came to exist for a field the API has never sent (ADR 0003 in the backend
repo). The generated file is committed, so a clone builds without the backend checked out.

## TypeScript Best Practices

- Use strict type checking
- Prefer type inference when the type is obvious
- Avoid the `any` type; use `unknown` when type is uncertain
- `noPropertyAccessFromIndexSignature` is on. Environment variables are declared in `env.d.ts`, and
  `process.env.X` must stay dot-accessed: Next only inlines `NEXT_PUBLIC_*` written that way

## Next.js Best Practices

- The App Router only; routes live in `src/app`
- `output: 'export'` is deliberate: the build is static files Nginx serves next to the API. There
  are no Server Components doing data work, no route handlers and no middleware. Adding any of
  those means dropping static export, which is a deployment change — raise it rather than assume it
- Every page is a client component, because the session lives in `localStorage`
- Route segments code-split on their own; do not hand-roll lazy loading
- Use `next/link` for navigation and `next/navigation` (`useRouter`, `usePathname`) for the rest
- Do not use `useSearchParams`: under static export it forces a Suspense boundary. Read
  `window.location.search` in an effect or event handler instead
- Use `next/image` for static images, remembering the optimizer is off under export

## Accessibility Requirements

- It MUST pass all AXE checks.
- It MUST follow all WCAG AA minimums, including focus management, color contrast, and ARIA
  attributes.
- `eslint-plugin-jsx-a11y` runs as part of `next/core-web-vitals`; keep it clean

## Components

- Keep components small and focused on a single responsibility
- Keep the shared components in `src/components/ui` presentational: they take props and render, and
  do not fetch
- Prefer composition over configuration flags
- Use `useResource` (`src/lib/resource.ts`) for reads, not bare `useEffect` + `fetch`
- Use `useForm` (`src/lib/form.ts`) for forms. It is deliberately small and has no dependency: rules
  declared per field, errors held back until a field is touched, and a submit action that can return
  the errors the server blamed on individual fields. Do not add a form library without asking
- Repeating or non-text inputs (the role rows, the site checkboxes) stay as plain `useState` rather
  than being bent into the form hook

## State Management

- `useState` for local state; derive the rest during render
- Prefer deriving a value to mirroring it into state with an effect
- Do not call `setState` synchronously in an effect body, and do not read or write a ref during
  render — the React hook lint rules enforce both, and both have a derived alternative here (see
  `useResource` and `SessionProvider` for the patterns)
- The session is a context (`src/lib/session.tsx`); the tokens are an external store
  (`src/lib/tokens.ts`) so the fetch client can reach them outside of rendering

## Styling

- Tailwind 4, configured in `src/app/globals.css` via `@theme`. Use the design tokens (`bg-brand`,
  `text-ink`, `border-line`, `rounded-card`, `rounded-field`) rather than raw colours
- Compose class names as template strings; do not add a classname utility library

## Access control

Inside an organization, screens gate on **permissions, never role names**, the same rule the API
follows. The guards in `src/components/guards.tsx` and the menu in `src/lib/nav.ts` read the same
permissions, so they cannot disagree.

Above an organization it is the **tier**, not a permission: system and national administrators are
flags on the user and are members of nothing, so they hold no grants. Use `<Guard adminTier>` or
`<Guard systemAdmin>`, mirroring the API's `RequireAdminTier` and `RequireSystemAdmin`. Do not
invent `admin.*` permissions — there are none.

Guards are a courtesy, not a security boundary: the API checks every request.

## Checks

Run all four before calling work done:

```sh
pnpm test          # vitest
pnpm run typecheck # tsc --noEmit
pnpm run lint      # eslint
pnpm run build     # the static export, which also fails on type errors
```

After changing the API contract, also run `pnpm run verify-contract` and `pnpm run codegen`, and
commit the regenerated types.
