/**
 * Checks that the OpenAPI contract agrees with the Go structs that produce it.
 *
 * This exists because the dashboard's generated types are only as true as the
 * contract. `required` in the spec is a claim that the API always sends a
 * field; if a handler can omit one, the generated type says `string` where the
 * browser gets `undefined`, and nothing fails until a screen reads it. That is
 * how `Role.organization_id` survived in hand-written types for a field this
 * API has never sent (ADR 0003 in the backend repo).
 *
 * It is the cheap end of the "contract" test level in §17 of the plan: a real
 * version would validate live responses against the spec. This only compares
 * two pieces of source, by regex over Go and YAML, so it is deliberately
 * fail-loud: a schema or struct it cannot find is an error, never a pass.
 *
 * The struct-to-schema mapping below is hand-maintained. A new response schema
 * the dashboard consumes should be added to it.
 */
import { existsSync, readFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';

const DEFAULT_SPEC = '../kawaa/api/openapi.yaml';
const specPath = resolve(process.env.KAWAA_OPENAPI ?? DEFAULT_SPEC);
// The backend sits beside api/ in the same repo.
const backend = join(dirname(dirname(specPath)), 'backend');

/** schema name -> [file under backend/, Go struct name] */
const MAP = {
  StorageHealth: ['internal/server/storage.go', 'StorageHealth'],
  TableSize: ['internal/server/storage.go', 'TableSize'],
  QueryStat: ['internal/platform/db/querystats.go', 'QueryStat'],
  OrganizationActivity: ['internal/modules/organizations/activity.go', 'Activity'],
  PlatformHealth: ['internal/server/health.go', 'PlatformHealth'],
  ServiceHealth: ['internal/server/health.go', 'ServiceHealth'],
  DatabaseHealth: ['internal/server/health.go', 'DatabaseHealth'],
  RuntimeHealth: ['internal/server/health.go', 'RuntimeHealth'],
  TrafficHealth: ['internal/platform/httpx/stats.go', 'Traffic'],
  FailedRequest: ['internal/platform/httpx/stats.go', 'FailedRequest'],
  Loan: ['internal/modules/loans/loans.go', 'Loan'],
  LoanRepayment: ['internal/modules/loans/loans.go', 'Repayment'],
  OversightOpenLoan: ['internal/modules/oversight/report.go', 'OpenLoan'],
  MillingLotLine: ['internal/modules/drymill/service.go', 'LotLine'],
  MillingFee: ['internal/modules/drymill/service.go', 'Fee'],
  MillingFees: ['internal/modules/drymill/service.go', 'Fees'],
  MillingClient: ['internal/modules/drymill/service.go', 'Client'],
  MillingOutput: ['internal/modules/drymill/service.go', 'Output'],
  MillingPayment: ['internal/modules/drymill/service.go', 'Payment'],
  MillingLot: ['internal/modules/drymill/service.go', 'Lot'],
  DryMillScreen: ['internal/modules/drymill/screens.go', 'Screen'],
  DryMillLine: ['internal/modules/drymill/drymill.go', 'Line'],
  DryMillIncomingLine: ['internal/modules/drymill/drymill.go', 'IncomingLine'],
  DryMillIncoming: ['internal/modules/drymill/drymill.go', 'Incoming'],
  DryMillDocument: ['internal/modules/drymill/drymill.go', 'Document'],
  DryMill: ['internal/modules/drymill/drymill.go', 'Mill'],
  OversightFlow: ['internal/modules/oversight/traceability.go', 'Flow'],
  OversightYield: ['internal/modules/oversight/traceability.go', 'Yield'],
  OversightChanges: ['internal/modules/oversight/traceability.go', 'Changes'],
  OversightCorrection: ['internal/modules/oversight/traceability.go', 'Correction'],
  OversightLoadLoss: ['internal/modules/oversight/traceability.go', 'LoadLoss'],
  OversightCountDifference: ['internal/modules/oversight/traceability.go', 'CountDifference'],
  OversightTraceability: ['internal/modules/oversight/traceability.go', 'Traceability'],
  OversightSummaryRow: ['internal/modules/oversight/summary.go', 'SummaryRow'],
  RegulatorMinimumPrice: ['internal/modules/oversight/minimum.go', 'MinimumPrice'],
  RegulatorMinimumPrices: ['internal/modules/oversight/minimum.go', 'MinimumPrices'],
  OversightWarning: ['internal/modules/oversight/report.go', 'Warning'],
  OversightFormPrice: ['internal/modules/oversight/report.go', 'FormPrice'],
  OversightFarmerPay: ['internal/modules/oversight/report.go', 'FarmerPay'],
  OversightWorkerPay: ['internal/modules/oversight/report.go', 'WorkerPay'],
  OversightCategoryAmount: ['internal/modules/oversight/report.go', 'CategoryAmount'],
  OversightBooks: ['internal/modules/oversight/report.go', 'Books'],
  OversightCoffeeRow: ['internal/modules/oversight/report.go', 'CoffeeRow'],
  OversightMembers: ['internal/modules/oversight/report.go', 'Members'],
  OversightSiteCount: ['internal/modules/oversight/report.go', 'SiteCount'],
  OversightStructure: ['internal/modules/oversight/report.go', 'Structure'],
  OversightReport: ['internal/modules/oversight/report.go', 'Report'],
  OversightBuyerLine: ['internal/modules/stock/report.go', 'BuyerLine'],
  OversightBuyerBook: ['internal/modules/stock/report.go', 'BuyerBook'],
  ApprovalProgress: ['internal/platform/approvals/approvals.go', 'Progress'],
  ApprovalVoter: ['internal/platform/approvals/approvals.go', 'Voter'],
  ApprovalContact: ['internal/platform/approvals/approvals.go', 'Contact'],
  ApprovalBand: ['internal/platform/approvals/rules.go', 'Band'],
  ApprovalRules: ['internal/platform/approvals/rules.go', 'Rules'],
  Attachment: ['internal/modules/attachments/attachments.go', 'Attachment'],
  TokenPair: ['internal/modules/identity/service.go', 'TokenPair'],
  User: ['internal/modules/identity/service.go', 'UserView'],
  Me: ['internal/modules/identity/service.go', 'MeResult'],
  OrgSummary: ['internal/modules/identity/service.go', 'OrgSummary'],
  TwoFactorChallenge: ['internal/modules/identity/twofactor.go', 'TwoFactorChallenge'],
  TwoFactorStatus: ['internal/modules/identity/twofactor.go', 'TwoFactorStatus'],
  TwoFactorSetup: ['internal/modules/identity/twofactor.go', 'TwoFactorSetup'],
  TwoFactorEnabled: ['internal/modules/identity/twofactor.go', 'TwoFactorEnabled'],
  Organization: ['internal/modules/organizations/service.go', 'Organization'],
  Branch: ['internal/modules/organizations/branches.go', 'Branch'],
  Facility: ['internal/modules/organizations/service.go', 'Facility'],
  PermissionGrant: ['internal/platform/authz/authz.go', 'GrantView'],
  Member: ['internal/modules/identity/members.go', 'MemberView'],
  Role: ['internal/modules/identity/members.go', 'RoleView'],
  Assignment: ['internal/platform/siteaccess/siteaccess.go', 'Assignment'],
  Agent: ['internal/modules/agents/service.go', 'Agent'],
  Transporter: ['internal/modules/transport/transporters.go', 'Transporter'],
  Admin: ['internal/modules/identity/admins.go', 'AdminView'],
  Permission: ['internal/modules/identity/members.go', 'PermissionView'],
  Farmer: ['internal/modules/farmers/model.go', 'Farmer'],
  CoffeeType: ['internal/modules/catalog/catalog.go', 'CoffeeType'],
  Grade: ['internal/modules/catalog/catalog.go', 'Grade'],
  Session: ['internal/modules/sessions/sessions.go', 'Session'],
  Price: ['internal/modules/pricing/pricing.go', 'Price'],
  PriceBoard: ['internal/modules/pricing/pricing.go', 'Board'],
  ReferencePrice: ['internal/modules/pricing/pricing.go', 'ReferencePrice'],
  TransportRate: ['internal/modules/transport/rates.go', 'Rate'],
  DuplicateCandidate: ['internal/modules/farmers/model.go', 'Candidate'],
  FarmerGroup: ['internal/modules/farmers/model.go', 'Group'],
  Farm: ['internal/modules/farmers/model.go', 'Farm'],
};

if (!existsSync(specPath) || !existsSync(backend)) {
  console.error(`Need the backend repo checked out to verify the contract.`);
  console.error(`  spec:    ${specPath}`);
  console.error(`  backend: ${backend}`);
  console.error(`\nKAWAA_OPENAPI=/path/to/openapi.yaml pnpm run verify-contract`);
  process.exit(1);
}

const spec = readFileSync(specPath, 'utf8');

/** The `required` list and property names of one schema. */
function schemaOf(name) {
  const block = new RegExp(`^    ${name}:\\n((?:      .*\\n|\\n(?=      ))*)`, 'm').exec(spec);
  if (!block) return null;
  const body = block[1];
  // The list may be inline or span lines, so match through the closing bracket.
  // Failing to find one at all is an error, not an empty list: silently
  // treating a schema as having no required fields would hide a phantom field.
  const req = /^ {6}required:\s*\[([^\]]*)\]/m.exec(body);
  if (!req) return null;
  const required = req[1]
    .split(',')
    .map((f) => f.trim())
    .filter(Boolean);
  const props = /^ {6}properties:\n((?:        .*\n|\n(?=        ))*)/m.exec(body);
  const names = props ? [...props[1].matchAll(/^ {8}([a-z0-9_]+):/gm)].map((m) => m[1]) : [];
  return { required, props: names };
}

/** json tag names of a Go struct, and which carry omitempty. */
function structOf(file, name) {
  const src = readFileSync(join(backend, file), 'utf8');
  const m = new RegExp(`type ${name} struct \\{\\n([\\s\\S]*?)\\n\\}`).exec(src);
  if (!m) return null;
  const fields = [];
  const omit = [];
  for (const line of m[1].split('\n')) {
    const tag = /json:"([^"]+)"/.exec(line);
    if (!tag) continue;
    const [field, ...opts] = tag[1].split(',');
    fields.push(field);
    if (opts.includes('omitempty')) omit.push(field);
  }
  return { fields, omit };
}

const only = (a, b) => [...a].filter((x) => !b.includes(x)).sort();
let problems = 0;
let checked = 0;

for (const [name, [file, struct]] of Object.entries(MAP)) {
  const s = schemaOf(name);
  const g = s && structOf(file, struct);
  if (!s) {
    console.error(`FAIL ${name}: no such schema in the contract, or it declares no required list`);
    problems++;
    continue;
  }
  if (!g) {
    console.error(`FAIL ${name}: no struct ${struct} in ${file}`);
    problems++;
    continue;
  }

  const notes = [];
  // The one that matters: the contract promises a field the API never sends.
  const phantom = only(s.required, g.fields);
  if (phantom.length) {
    notes.push(`contract requires fields the API never sends: ${phantom.join(', ')}`);
  }
  const omissible = s.required.filter((f) => g.omit.includes(f));
  if (omissible.length) {
    notes.push(`required but omitempty: ${omissible.join(', ')}`);
  }
  const drift = [...only(s.props, g.fields), ...only(g.fields, s.props)].sort();
  if (drift.length) {
    notes.push(`properties and struct differ: ${drift.join(', ')}`);
  }
  const weak = only(g.fields, s.required);

  checked += g.fields.length;
  if (notes.length) {
    problems++;
    console.error(`FAIL ${name.padEnd(16)} ${notes.join('; ')}`);
  } else if (weak.length) {
    console.log(`warn ${name.padEnd(16)} sent but not required: ${weak.join(', ')}`);
  } else {
    console.log(`ok   ${name.padEnd(16)} ${String(g.fields.length).padStart(2)} fields`);
  }
}

console.log(
  `\n${Object.keys(MAP).length} schemas, ${checked} fields, ${problems} problem${problems === 1 ? '' : 's'}`,
);
process.exit(problems ? 1 : 0);
