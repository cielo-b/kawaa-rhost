import coreWebVitals from 'eslint-config-next/core-web-vitals';
import typescript from 'eslint-config-next/typescript';

/**
 * Flat config. `next/core-web-vitals` brings in eslint-plugin-jsx-a11y, which
 * is what keeps the accessibility rules in CLAUDE.md enforceable rather than
 * aspirational.
 */
const config = [
  // api-types.ts is generated from the OpenAPI contract; see scripts/.
  { ignores: ['.next/**', 'out/**', 'node_modules/**', 'src/lib/api-types.ts'] },
  ...coreWebVitals,
  ...typescript,
];

export default config;
