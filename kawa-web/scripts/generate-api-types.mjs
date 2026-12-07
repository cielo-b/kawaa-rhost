/**
 * Generates src/lib/api-types.ts from the Kawaa OpenAPI contract.
 *
 * The contract lives in the backend repo (kawaa/api/openapi.yaml), which is a
 * separate checkout, so this reads it from a sibling directory by default and
 * KAWAA_OPENAPI overrides that. The generated file is committed, so a fresh
 * clone can install, typecheck and build without the backend repo present —
 * only regenerating needs it.
 *
 * openapi-typescript is run through pnpm dlx at a pinned version rather than being a
 * devDependency: its peer range is typescript@^5.x and this project is on 6, and
 * since only its output is consumed there is no reason to put a knowingly
 * unsatisfiable peer constraint in the lockfile.
 */
import { createHash } from 'node:crypto';
import { execFileSync } from 'node:child_process';
import { existsSync, readFileSync, writeFileSync } from 'node:fs';
import { resolve } from 'node:path';

const GENERATOR = 'openapi-typescript@7.13.0';
const DEFAULT_SPEC = '../kawaa/api/openapi.yaml';
const OUT = 'src/lib/api-types.ts';

const specPath = resolve(process.env.KAWAA_OPENAPI ?? DEFAULT_SPEC);

if (!existsSync(specPath)) {
  console.error(`Cannot find the OpenAPI contract at:\n  ${specPath}\n`);
  console.error('Check out the backend repo beside this one, or point at the spec:');
  console.error('  KAWAA_OPENAPI=/path/to/openapi.yaml pnpm run codegen\n');
  console.error(`${OUT} is committed, so this is only needed to regenerate it.`);
  process.exit(1);
}

console.log(`Generating ${OUT}\n  from ${specPath}`);
execFileSync('pnpm', ['dlx', GENERATOR, specPath, '-o', OUT], { stdio: 'inherit' });

// Record which contract this came from, so drift is visible in a diff.
const digest = createHash('sha256').update(readFileSync(specPath)).digest('hex').slice(0, 16);
const header = [
  '/**',
  ' * GENERATED FILE — DO NOT EDIT.',
  ' *',
  ' * Run `pnpm run codegen` to regenerate from the OpenAPI contract.',
  ' * Import from `./models` rather than from here: that file gives these',
  ' * schemas their short names and adds the few types the contract does not',
  ' * cover yet.',
  ' *',
  ` * Source:    ${process.env.KAWAA_OPENAPI ?? DEFAULT_SPEC}`,
  ` * Spec hash: sha256:${digest}`,
  ` * Generator: ${GENERATOR}`,
  ' */',
  '',
].join('\n');

writeFileSync(OUT, header + readFileSync(OUT, 'utf8'));
console.log(`\nDone. Spec hash sha256:${digest}`);
