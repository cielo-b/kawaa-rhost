/**
 * The API's types, and the few things the contract does not cover.
 *
 * The schemas come from `api-types.ts`, which `pnpm run codegen` generates from
 * the Kawaa OpenAPI contract — so these names stay in step with the API
 * instead of being mirrored by hand. Import from here rather than from
 * `api-types`: the generated names are deep (`components['schemas']['X']`) and
 * this is where the gaps are filled.
 *
 * Three kinds of thing live below:
 *   1. Aliases for generated schemas, which is most of it.
 *   2. Shapes the contract expresses inline per endpoint, such as a page.
 *   3. Types for endpoints that do not exist yet, clearly marked.
 */
import type { components } from './api-types';

type Schemas = components['schemas'];

// --- 1. Straight from the contract -----------------------------------------

export type Tokens = Schemas['TokenPair'];
export type AppDownload = Schemas['AppDownload'];
export type User = Schemas['User'];
export type Me = Schemas['Me'];
export type OrgSummary = Schemas['OrgSummary'];
export type Organization = Schemas['Organization'];
export type OrganizationType = Schemas['OrganizationType'];
export type OrganizationLevel = Schemas['OrganizationLevel'];
export type RegulatorGrant = Schemas['RegulatorGrant'];
export type OversightFinance = Schemas['OversightFinance'];
export type DryMill = Schemas['DryMill'];
export type DryMillDocument = Schemas['DryMillDocument'];
export type DryMillIncoming = Schemas['DryMillIncoming'];
export type DryMillLine = Schemas['DryMillLine'];
export type DryMillScreen = Schemas['DryMillScreen'];
export type MillingFee = Schemas['MillingFee'];
export type Loan = Schemas['Loan'];
export type MillingFees = Schemas['MillingFees'];
export type MillingClient = Schemas['MillingClient'];
export type MillingLot = Schemas['MillingLot'];
export type OversightTraceability = Schemas['OversightTraceability'];
export type OversightSummaryRow = Schemas['OversightSummaryRow'];
export type RegulatorMinimumPrice = Schemas['RegulatorMinimumPrice'];
export type RegulatorMinimumPrices = Schemas['RegulatorMinimumPrices'];
export type OversightReport = Schemas['OversightReport'];
export type OversightWarning = Schemas['OversightWarning'];
export type OversightFarmerPay = Schemas['OversightFarmerPay'];
export type OversightWorkerPay = Schemas['OversightWorkerPay'];
export type OversightBooks = Schemas['OversightBooks'];
export type OversightBuyerBook = Schemas['OversightBuyerBook'];
export type OversightCoffeeRow = Schemas['OversightCoffeeRow'];
export type OversightMembers = Schemas['OversightMembers'];
export type OversightStructure = Schemas['OversightStructure'];
export type RegulatorScope = Schemas['RegulatorScope'];
export type RegulatorCooperative = Schemas['RegulatorCooperative'];
export type OversightSeason = Schemas['OversightSeason'];
export type OversightStockRow = Schemas['OversightStockRow'];
export type OversightFarmer = Schemas['OversightFarmer'];
export type OversightPrice = Schemas['OversightPrice'];
export type PermissionGrant = Schemas['PermissionGrant'];
export type Branch = Schemas['Branch'];
export type Facility = Schemas['Facility'];
export type FacilityType = Schemas['FacilityType'];
export type GeoPoint = Schemas['GeoPoint'];
export type Member = Schemas['Member'];
export type Role = Schemas['Role'];
export type Agent = Schemas['Agent'];
export type Transporter = Schemas['Transporter'];
export type Assignment = Schemas['Assignment'];
export type Admin = Schemas['Admin'];
export type Permission = Schemas['Permission'];
export type PermissionOverride = Schemas['PermissionOverride'];
/** What a person's roles give them, and the exceptions set on top. */
export type MemberPermissions = Schemas['MemberPermissions'];
export type Farmer = Schemas['Farmer'];
export type FarmerStatus = Schemas['FarmerStatus'];
export type FarmerGroup = Schemas['FarmerGroup'];
/** A farmer with their plots and consents, which only the detail endpoint sends. */
export type FarmerDetail = Schemas['FarmerDetail'];
export type Farm = Schemas['Farm'];
/** What the EUDR rules still want for a plot, as the API computes it. */
export type EudrStatus = Farm['eudr_status'];
/** A possible duplicate of a farmer being registered. */
export type DuplicateCandidate = Schemas['DuplicateCandidate'];
export type DuplicateReason = DuplicateCandidate['reasons'][number];
export type Gender = Schemas['Farmer']['gender'];
export type MembershipStatus = Schemas['Farmer']['membership_status'];
export type FarmerPayoutMethod = Schemas['Farmer']['payout_method'];
export type AdminLevel = Schemas['AdminLevel'];

// Seasons and pricing. The API calls a buying season a *session*, and so do
// these aliases, because they are the contract's names; the screens say
// "season", which is what the cooperatives and the field app call it.
export type Session = Schemas['Session'];
export type SessionStatus = Schemas['SessionStatus'];
export type Price = Schemas['Price'];
export type PriceBoard = Schemas['PriceBoard'];
export type ApprovalStatus = Schemas['ApprovalStatus'];
export type CoffeeForm = Schemas['CoffeeForm'];
export type CoffeeType = Schemas['CoffeeType'];
export type Grade = Schemas['Grade'];
export type ReferencePrice = Schemas['ReferencePrice'];
export type TransportRate = Schemas['TransportRate'];
/** How a transport rate is charged, and who pays it. */
export type RateModel = TransportRate['model'];
export type RatePayer = TransportRate['payer'];
/** Which part of the journey a rate pays for. */
export type TransportLeg = TransportRate['leg'];

/** One role a member holds, which the contract nests inside Member. */
export type MemberRole = Schemas['Member']['roles'][number];

/** One site in a season, which the contract nests inside Session. */
export type SessionSite = Schemas['Session']['sites'][number];
/** The status of one site within a season, which is not the season's own. */
export type SiteStatus = SessionSite['status'];
/** A season's transition history, which only the detail endpoint sends. */
export type SessionEvent = NonNullable<Schemas['Session']['events']>[number];

/** The three parts of the price board, which the contract nests inside it. */
export type BoardSite = Schemas['PriceBoard']['sites'][number];
export type BoardGrade = Schemas['PriceBoard']['grades'][number];
export type BoardCell = Schemas['PriceBoard']['prices'][number];

export type PaymentTerms = Schemas['Price']['payment_terms'];

// Agent money: the float the cooperative hands an agent, their own money in
// the coffee, and the commission they earn per kilo.
export type AgentMoney = Schemas['AgentMoney'];
export type AgentFloatMovement = Schemas['AgentFloatMovement'];
export type FloatKind = AgentFloatMovement['kind'];
export type AgentSettlement = Schemas['AgentSettlement'];
export type SettlementStatus = AgentSettlement['status'];
export type AgentSettlementItem = Schemas['AgentSettlementItem'];
export type SettlementItemKind = AgentSettlementItem['kind'];

// Loads sent from a site to a washing station, and what the station weighed.
export type Delivery = Schemas['Delivery'];
export type DeliveryStatus = Schemas['DeliveryStatus'];
export type Dispatch = Schemas['Dispatch'];
export type Trip = Schemas['Trip'];
export type TransporterFees = Schemas['TransporterFees'];
export type TransporterPayment = Schemas['TransporterPayment'];
export type LoadLine = Schemas['LoadLine'];

// The audit log: who did what to which record, and what it recorded.
export type AuditEntry = Schemas['AuditEntry'];
export type LabourWorker = Schemas['LabourWorker'];
export type LabourDay = Schemas['LabourDay'];
export type LabourOwed = Schemas['LabourOwed'];
export type LabourPayment = Schemas['LabourPayment'];
export type LabourReport = Schemas['LabourReport'];
export type LabourAttendanceRow = Schemas['LabourAttendanceRow'];
export type LabourAttendanceRange = Schemas['LabourAttendanceRange'];
export type StockOnHand = Schemas['StockOnHand'];
export type StockOnHandLine = Schemas['StockOnHandLine'];
export type StockMovement = Schemas['StockMovement'];
export type StockMoveResult = Schemas['StockMoveResult'];
export type StockCountLine = Schemas['StockCountLine'];
export type StockCountResult = Schemas['StockCountResult'];
export type StockTolerance = Schemas['StockTolerance'];
export type StockSales = Schemas['StockSales'];
export type StockSaleLine = Schemas['StockSaleLine'];
export type StockSaleByGrade = Schemas['StockSaleByGrade'];
export type StockReceivables = Schemas['StockReceivables'];
export type StockReceivable = Schemas['StockReceivable'];
export type StockSalePayment = Schemas['StockSalePayment'];
export type BuyerAdvance = Schemas['BuyerAdvance'];
export type ApprovalBand = Schemas['ApprovalBand'];
export type ApprovalKind = Schemas['ApprovalKind'];
export type ApprovalProgress = Schemas['ApprovalProgress'];
export type ApprovalRules = Schemas['ApprovalRules'];
export type ApprovalVoter = Schemas['ApprovalVoter'];
export type ApprovalContact = Schemas['ApprovalContact'];
export type Attachment = Schemas['Attachment'];
export type AttachmentOwnerType = Schemas['AttachmentOwnerType'];
export type BuyerSummary = Schemas['BuyerSummary'];
export type StationBuyer = Schemas['StationBuyer'];
export type SavedBuyer = Schemas['SavedBuyer'];
export type BuyerStatement = Schemas['BuyerStatement'];
export type BuyerStatementLine = Schemas['BuyerStatementLine'];
export type BuyerAdvanceUse = Schemas['BuyerAdvanceUse'];
export type BuyerAdvanceRefund = Schemas['BuyerAdvanceRefund'];
export type SalePaymentMethod = Schemas['SalePaymentMethod'];
export type Expense = Schemas['Expense'];
export type ExpenseCategory = Schemas['ExpenseCategory'];
export type ExpenseSettings = Schemas['ExpenseSettings'];
export type ExpenseStatus = Schemas['ExpenseStatus'];
export type ExpensePaidFrom = Schemas['ExpensePaidFrom'];
export type ExpenseTreatment = Schemas['ExpenseTreatment'];
export type LedgerBalance = Schemas['LedgerBalance'];
export type Journal = Schemas['Journal'];
export type JournalEntry = Schemas['JournalEntry'];
export type JournalLine = Schemas['JournalLine'];
export type CashBookAccount = Schemas['CashBookAccount'];
export type CashBookView = Schemas['CashBookView'];
export type CashBookPurpose = Schemas['CashBookPurpose'];
export type CashBookEntry = Schemas['CashBookEntry'];
export type CashBookLine = Schemas['CashBookLine'];
export type CashBookStatement = Schemas['CashBookStatement'];
export type FarmerOwed = Schemas['FarmerOwed'];
export type FarmerPaymentRun = Schemas['FarmerPaymentRun'];
export type FarmerPaymentRunLine = Schemas['FarmerPaymentRunLine'];
export type FarmerRunKind = Schemas['FarmerRunKind'];
export type FarmerRunStatus = Schemas['FarmerRunStatus'];
export type FarmerPayMethod = Schemas['FarmerPayMethod'];
export type StockCarrier = Schemas['StockCarrier'];
export type StockOutRequest = Schemas['StockOutRequest'];
export type StockOutRequestLine = Schemas['StockOutRequestLine'];

/** The weight difference allowed before a weighing is flagged. */
export type WeightTolerance = Schemas['WeightTolerance'];

export type EmploymentType = Schemas['Agent']['employment_type'];
export type PayoutMethod = Schemas['Agent']['payout_method'];
export type VehicleType = Schemas['Transporter']['vehicle_type'];

// --- 2. Shapes the contract states per endpoint rather than as a schema ----

/**
 * Every cursor-paged list answers with this. The contract spells it out at
 * each endpoint rather than naming it, so it cannot be generated as a generic.
 */
export interface Page<T> {
  items: T[];
  next_cursor: string | null;
}

/** What a finished sign-in answers with: the tokens and the caller's organizations. */
export type LoginResult = Schemas['LoginResult'];

/**
 * What POST /auth/login answers with for someone who has turned on two-factor
 * sign-in, in place of tokens. Only this carries `two_factor_required`.
 */
export type TwoFactorChallenge = Schemas['TwoFactorChallenge'];
export type TwoFactorStatus = Schemas['TwoFactorStatus'];
export type TwoFactorSetup = Schemas['TwoFactorSetup'];
export type TwoFactorEnabled = Schemas['TwoFactorEnabled'];
/** The platform's session rules: idle sign-out and the failed-login lockout. */
export type SecuritySettings = Schemas['SecuritySettings'];
export type PlatformHealth = Schemas['PlatformHealth'];
export type OrganizationActivity = Schemas['OrganizationActivity'];
export type ServiceHealth = Schemas['ServiceHealth'];
export type StorageHealth = Schemas['StorageHealth'];
/** A session, with the backup codes of the two-step a person was made to set up at sign-in. */
export type EnrolledLogin = Schemas['EnrolledLogin'];

// --- Labels ----------------------------------------------------------------

/**
 * How each code reads on screen. These are presentation, not contract: the
 * values are checked against the generated enums, so dropping or renaming one
 * in the spec breaks the build here rather than silently showing a raw code.
 */
export const ADMIN_LEVELS: { value: AdminLevel; label: string }[] = [
  { value: 'system', label: 'System' },
  { value: 'national', label: 'National' },
];

/** The types an organization can be registered as. Others may still exist on older records. */
export const ORGANIZATION_TYPE_CHOICES: { value: OrganizationType; label: string }[] = [
  { value: 'cooperative', label: 'Cooperative' },
  { value: 'regulator', label: 'Regulator' },
  { value: 'exporter', label: 'Exporter' },
];

export const ORGANIZATION_LEVELS: { value: OrganizationLevel; label: string }[] = [
  { value: 'public', label: 'Public' },
  { value: 'private', label: 'Private' },
  { value: 'semi_private', label: 'Semi-private' },
];

/** What a regulator can be allowed to see of a cooperative. */
export const REGULATOR_SCOPES: { value: RegulatorScope; label: string; hint: string }[] = [
  {
    value: 'purchases_stock',
    label: 'Purchases & stock',
    hint: 'Purchases, stock levels and sales',
  },
  {
    value: 'farmers_members',
    label: 'Farmers & members',
    hint: 'The farmer register and member list',
  },
  {
    value: 'prices_finance',
    label: 'Prices & finance',
    hint: 'Approved prices, payments and expenses',
  },
  { value: 'statistics', label: 'Statistics only', hint: 'Totals, with no individual records' },
];

export const ORGANIZATION_TYPES: { value: OrganizationType; label: string }[] = [
  { value: 'cooperative', label: 'Cooperative' },
  { value: 'washing_station', label: 'Washing station' },
  { value: 'processor', label: 'Processor' },
  { value: 'exporter', label: 'Exporter' },
  { value: 'transport_company', label: 'Transport company' },
  { value: 'regulator', label: 'Regulator' },
  { value: 'other', label: 'Other' },
];

export const GENDERS: { value: Gender; label: string }[] = [
  { value: 'female', label: 'Female' },
  { value: 'male', label: 'Male' },
  { value: 'other', label: 'Other' },
  { value: 'unspecified', label: 'Prefer not to say' },
];

/** Whether the farmer belongs to the cooperative, or only sells to it. */
export const MEMBERSHIP_STATUSES: { value: MembershipStatus; label: string }[] = [
  { value: 'member', label: 'Member' },
  { value: 'non_member', label: 'Not a member' },
  { value: 'applicant', label: 'Applied to join' },
];

/**
 * Why a farmer might already be registered. A matching national ID is the one
 * the API refuses outright: the others are judgement calls for the registrar.
 */
export const DUPLICATE_REASONS: { value: DuplicateReason; label: string }[] = [
  { value: 'same_national_id', label: 'Same national ID' },
  { value: 'same_phone', label: 'Same phone number' },
  { value: 'very_similar_name', label: 'Very similar name' },
  { value: 'similar_name_same_village', label: 'Similar name in the same village' },
];

export const FARMER_STATUSES: { value: FarmerStatus; label: string }[] = [
  { value: 'pending_verification', label: 'Pending verification' },
  { value: 'active', label: 'Active' },
  { value: 'suspended', label: 'Suspended' },
  { value: 'exited', label: 'Exited' },
  { value: 'merged', label: 'Merged' },
];

export const FACILITY_TYPES: { value: FacilityType; label: string }[] = [
  { value: 'collection_site', label: 'Collection site' },
  { value: 'washing_station', label: 'Washing station' },
  { value: 'dry_mill', label: 'Dry mill' },
  { value: 'warehouse', label: 'Warehouse' },
  { value: 'office', label: 'Office' },
];

export const VEHICLE_TYPES: { value: VehicleType; label: string }[] = [
  { value: 'foot', label: 'On foot' },
  { value: 'bicycle', label: 'Bicycle' },
  { value: 'motorcycle', label: 'Motorcycle' },
  { value: 'car', label: 'Car' },
  { value: 'pickup', label: 'Pickup' },
  { value: 'truck', label: 'Truck' },
];

export const EMPLOYMENT_TYPES: { value: EmploymentType; label: string }[] = [
  { value: 'employee', label: 'Employee' },
  { value: 'commissioned', label: 'Commissioned' },
  { value: 'volunteer', label: 'Volunteer' },
];

/** Cash leaving the office for an agent, or coming back from them. */
export const FLOAT_KINDS: { value: FloatKind; label: string }[] = [
  { value: 'issued', label: 'Given to the agent' },
  { value: 'returned', label: 'Handed back' },
];

/**
 * Where a statement stands. Nothing is paid until somebody other than the
 * person who drew it up has approved it, and rejecting one puts everything it
 * covered back on the agent's outstanding list.
 */
export const SETTLEMENT_STATUSES: { value: SettlementStatus; label: string }[] = [
  { value: 'pending_approval', label: 'Waiting for approval' },
  { value: 'approved', label: 'Approved, not paid' },
  { value: 'paid', label: 'Paid' },
  { value: 'rejected', label: 'Refused' },
];

/** What one line of a statement pays for. */
export const SETTLEMENT_ITEM_KINDS: { value: SettlementItemKind; label: string }[] = [
  { value: 'own_money_delivery', label: 'Own money at the scale' },
  { value: 'own_money_payment', label: 'Own money paid later' },
  { value: 'commission', label: 'Commission' },
];

export const PAYOUT_METHODS: { value: PayoutMethod; label: string }[] = [
  { value: 'cash', label: 'Cash' },
  { value: 'mtn_momo', label: 'MTN MoMo' },
  { value: 'airtel_money', label: 'Airtel Money' },
  { value: 'bank', label: 'Bank' },
];

/** How a buyer paid for coffee a station sold. */
export const SALE_PAYMENT_METHODS: { value: SalePaymentMethod; label: string }[] = [
  { value: 'cash', label: 'Cash' },
  { value: 'mobile_money', label: 'Mobile money' },
  { value: 'bank_transfer', label: 'Bank transfer' },
  { value: 'cheque', label: 'Cheque' },
];

/** How a payment on a sale reads when shown: the ways money arrives, and an advance applied to it. */
export const SALE_PAYMENT_SHOWN: { value: SalePaymentMethod; label: string }[] = [
  ...SALE_PAYMENT_METHODS,
  { value: 'advance', label: 'From an advance' },
];

export const ADVANCE_STATUSES: { value: BuyerAdvance['status']; label: string }[] = [
  { value: 'open', label: 'Held for the buyer' },
  { value: 'used', label: 'Used up' },
  { value: 'cancelled', label: 'Cancelled' },
];

export const SALE_STATUSES: { value: StockReceivable['status']; label: string }[] = [
  { value: 'unpaid', label: 'Not paid' },
  { value: 'partly_paid', label: 'Part paid' },
  { value: 'paid', label: 'Paid' },
];

export const CASH_BOOK_ACCOUNTS: { value: CashBookAccount; label: string }[] = [
  { value: 'cash', label: 'Cash box' },
  { value: 'bank', label: 'Bank' },
  { value: 'mobile_money', label: 'Mobile money' },
];

export const FARMER_RUN_KINDS: { value: FarmerRunKind; label: string }[] = [
  { value: 'owed', label: 'What is owed' },
  { value: 'second', label: 'Second payment' },
];

export const FARMER_RUN_STATUSES: { value: FarmerRunStatus; label: string }[] = [
  { value: 'pending_approval', label: 'Waiting for approval' },
  { value: 'approved', label: 'Approved, to pay' },
  { value: 'rejected', label: 'Rejected' },
  { value: 'paid', label: 'Paid' },
  { value: 'cancelled', label: 'Cancelled' },
];

export const FARMER_PAY_METHODS: { value: FarmerPayMethod; label: string }[] = [
  { value: 'mobile_money', label: 'Mobile money' },
  { value: 'bank_transfer', label: 'Bank transfer' },
  { value: 'cash', label: 'Cash' },
];

/** What the cash book statement can show: every account together, or one of them. */
export const CASH_BOOK_VIEWS: { value: CashBookView; label: string }[] = [
  { value: 'all', label: 'All accounts' },
  ...CASH_BOOK_ACCOUNTS,
];

export const EXPENSE_STATUSES: { value: ExpenseStatus; label: string }[] = [
  { value: 'pending', label: 'Waiting for approval' },
  { value: 'approved', label: 'Approved' },
  { value: 'rejected', label: 'Rejected' },
  { value: 'cancelled', label: 'Cancelled' },
];

export const EXPENSE_PAID_FROM: { value: ExpensePaidFrom; label: string }[] = [
  { value: 'cash', label: 'Cash' },
  { value: 'bank', label: 'Bank' },
  { value: 'mobile_money', label: 'Mobile money' },
  { value: 'on_credit', label: 'On credit (owed to the supplier)' },
];

export const EXPENSE_TREATMENTS: { value: ExpenseTreatment; label: string }[] = [
  { value: 'overhead', label: 'Overhead (written off in the period)' },
  { value: 'cost_of_coffee', label: 'Cost of the coffee (goes into what the coffee cost)' },
];

/**
 * A buying season's own status. `second_payment_settled` and `archived` come
 * after the season's coffee is sold, which is M5's screens, not these.
 */
export const SESSION_STATUSES: { value: SessionStatus; label: string }[] = [
  { value: 'draft', label: 'Draft' },
  { value: 'open', label: 'Open' },
  { value: 'closing_pending', label: 'Closing' },
  { value: 'closed', label: 'Closed' },
  { value: 'second_payment_settled', label: 'Second payment settled' },
  { value: 'archived', label: 'Archived' },
];

/** The status of one site inside a season, which is not the season's own. */
export const SITE_STATUSES: { value: SiteStatus; label: string }[] = [
  { value: 'pending', label: 'Not open yet' },
  { value: 'open', label: 'Open' },
  { value: 'closed', label: 'Closed' },
];

/**
 * The state coffee is in. A grade belongs to one form, and the regulator's
 * floor price is set per form, which is why both screens need these words.
 */
export const COFFEE_FORMS: { value: CoffeeForm; label: string }[] = [
  { value: 'cherry', label: 'Cherry' },
  { value: 'wet_parchment', label: 'Wet parchment' },
  { value: 'dry_parchment', label: 'Dry parchment' },
  { value: 'green', label: 'Green' },
];

/**
 * Where coffee in each form is handled, which is what a grade's form decides.
 *
 * The form is the stage in the chain (section 7D of the backend's readme):
 * cherry is what a farmer carries to a collection site, the washing station
 * turns it into parchment, and the dry mill hulls and sorts that into green
 * coffee by screen size. So choosing a grade's form is choosing where it is
 * graded — which the screens have to say out loud, because "Grade A" means a
 * different thing at each place.
 */
export const COFFEE_FORM_PLACES: { value: CoffeeForm; label: string }[] = [
  { value: 'cherry', label: 'Collection site' },
  { value: 'wet_parchment', label: 'Washing station' },
  { value: 'dry_parchment', label: 'Washing station' },
  { value: 'green', label: 'Dry mill' },
];

/**
 * The forms a cooperative buys from a farmer, and so the only ones a buying
 * season prices.
 *
 * That is cherry alone. Parchment is made at the washing station out of the
 * cherry it bought (dry parchment is weighed into its categories, A1, A2, A3,
 * before it is stored), and green coffee is hulled and sorted at the dry mill,
 * so neither is bought from anybody and a grade of those with no price at a
 * collection site is not a gap.
 *
 * A buying season's sites are collection sites: the API refuses to add any
 * other kind, which is why the board can be narrowed this way at all.
 */
export const FARMER_BOUGHT_FORMS: CoffeeForm[] = ['cherry'];

/**
 * How a transport rate is charged.
 *
 * `per_kg_with_min` is the one that needs a second number: a rate per kilo, but
 * never less than a floor per trip, so a transporter carrying two sacks down a
 * mountain is not paid a pittance.
 */
export const RATE_MODELS: { value: RateModel; label: string }[] = [
  { value: 'per_kg', label: 'Per kilo' },
  { value: 'per_sack', label: 'Per sack' },
  { value: 'per_trip', label: 'Per trip' },
  { value: 'per_kg_with_min', label: 'Per kilo, with a minimum per trip' },
];

/**
 * Who pays to move the coffee. `split` needs the farmer's share as a
 * percentage; the cooperative carries the rest.
 */
export const RATE_PAYERS: { value: RatePayer; label: string }[] = [
  { value: 'cooperative', label: 'The cooperative' },
  { value: 'farmer', label: 'The farmer' },
  { value: 'split', label: 'Split between them' },
];

/**
 * Which leg of the journey a rate pays for. A farm-to-site rate moves one
 * farmer's coffee in; a site-to-station rate moves a whole site's load on to a
 * washing station, which only the cooperative ever pays for.
 */
export const TRANSPORT_LEGS: { value: TransportLeg; label: string }[] = [
  { value: 'farm_to_site', label: 'Farm to collection site' },
  { value: 'site_to_station', label: 'Collection site to washing station' },
];

export function isFarmerBought(form: CoffeeForm): boolean {
  return FARMER_BOUGHT_FORMS.includes(form);
}

/**
 * When the farmer is paid. A deferred price is higher, because the farmer lets
 * the cooperative pay later; the due date is part of the price.
 */
export const PAYMENT_TERMS: { value: PaymentTerms; label: string }[] = [
  { value: 'paid_now', label: 'Paid now' },
  { value: 'deferred', label: 'Deferred' },
];

/** Where a proposed price has got to. Four-eyes: the proposer cannot approve. */
export const APPROVAL_STATUSES: { value: ApprovalStatus; label: string }[] = [
  { value: 'pending_approval', label: 'Waiting for approval' },
  { value: 'approved', label: 'Approved' },
  { value: 'rejected', label: 'Rejected' },
  { value: 'withdrawn', label: 'Withdrawn' },
];

/** Readable labels for the facility and organization type codes. */
export function labelFor(list: { value: string; label: string }[], value: string): string {
  return list.find((x) => x.value === value)?.label ?? value;
}
