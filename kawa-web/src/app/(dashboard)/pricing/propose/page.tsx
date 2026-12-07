'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useState } from 'react';

import { MillingFeeCard } from '@/components/dry-mill/milling-fee';
import { Guard } from '@/components/guards';
import { Button, LinkButton } from '@/components/ui/button';
import { TextField } from '@/components/ui/fields';
import { Banner, Card, Empty, Loading, PageHeader } from '@/components/ui/layout';
import { SeasonPicker } from '@/components/ui/season-picker';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { toRfc3339 } from '@/lib/datetime';
import { maxLength, pattern, useForm } from '@/lib/form';
import {
  COFFEE_FORMS,
  PAYMENT_TERMS,
  SITE_STATUSES,
  labelFor,
  type BoardGrade,
  type BoardSite,
  type Facility,
  type PaymentTerms,
  type Price,
  type PriceBoard,
  type ReferencePrice,
  type TransportRate,
} from '@/lib/models';
import {
  AMOUNT_PATTERN,
  editableAmount,
  formatPrice,
  isBelow,
  sameAmount,
  sharedAmount,
} from '@/lib/money';
import { indexBoard, priceableGrades } from '@/lib/pricing';
import { washingStations } from '@/lib/transport-rates';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';
import { useSeasonChoice, withSeason } from '@/lib/use-season';

export default function ProposePricesPage() {
  return (
    <Guard permissions={['pricing.create']}>
      <ProposePrices />
      <MillingFeeCard />
    </Guard>
  );
}

/** One cell of the grid: which site, which grade, and what was typed. */
interface Cell {
  facilityId: string;
  gradeId: string;
  value: string;
}

/**
 * The grid keyed by cell. The ids travel in the value rather than being parsed
 * back out of the key, so submitting the grid cannot depend on the key's shape.
 */
type Typed = Record<string, Cell>;

function cellKey(facilityId: string, gradeId: string): string {
  return `${facilityId}:${gradeId}`;
}

/**
 * What a cell shows: what the user typed, or the price in force if they have
 * not touched it.
 *
 * The grid opens on the prices already in force, so setting a season's second
 * round of prices is adjusting numbers rather than retyping a grid. That makes
 * "filled in" useless as a signal of intent, which is why the submit sends only
 * the cells whose value differs from the one underneath.
 */
function valueAt(typed: Typed, facilityId: string, gradeId: string, inForce: string): string {
  return typed[cellKey(facilityId, gradeId)]?.value ?? inForce;
}

/**
 * Setting the prices for a season.
 *
 * A proposal is not a price: every entry here becomes a *pending version* that
 * somebody else has to approve (four-eyes — the API refuses an approval by the
 * proposer), and nothing reaches the field until it does. The whole batch is
 * saved or none of it is, which is why this is one grid and one submit rather
 * than a price at a time.
 *
 * Prices are typed per site because they vary by site — distance, competition
 * and the local market all move them. The grid opens on the prices in force, so
 * the usual job — nudging last week's prices — is editing numbers rather than
 * filling a blank grid. Only the cells actually changed are proposed; clearing
 * one leaves that price alone rather than deleting it, because the API has no
 * way to withdraw a price in force and a blank is not a price.
 */
function ProposePrices() {
  const router = useRouter();
  const user = useSession();
  // Whether these prices take effect on save or wait for a second person. It
  // decides the wording and where the form goes afterwards, so the user is
  // never guessing which of the two happened.
  const immediate = user.pricesApproveOnSave;
  const seasons = useSeasonChoice();
  const seasonId = seasons.selected?.id ?? null;

  const fullBoard = useResource<PriceBoard | null>(
    () =>
      seasonId ? api.get<PriceBoard>(`/sessions/${seasonId}/price-board`) : Promise.resolve(null),
    null,
    [seasonId],
  );

  // Only the sites this user may price: their role may cover some of those they can see.
  const board = {
    ...fullBoard,
    value: fullBoard.value && {
      ...fullBoard.value,
      sites: fullBoard.value.sites.filter((s) => user.can('pricing.create', s.facility_id)),
    },
  };

  const references = useResource<ReferencePrice[]>(
    () =>
      seasonId
        ? api.items<ReferencePrice>(`/sessions/${seasonId}/reference-prices`)
        : Promise.resolve([]),
    [],
    [seasonId],
  );

  // The grid is repeating, non-text input, so it stays plain state rather than
  // being bent into the form hook.
  const [typed, setTyped] = useState<Typed>({});
  const [failure, setFailure] = useState('');
  /**
   * Which price is being set. It sits outside the form hook because it decides
   * what the whole grid means: a paid-now and a deferred price are two
   * different prices for the same grade, so switching this re-reads every cell
   * against the other one in force.
   */
  const [terms, setTerms] = useState<PaymentTerms>('paid_now');
  /**
   * The transport rate typed per site, and the washing station the load goes
   * to. Kept beside the grades because it is the other thing a kilo costs at a
   * site: the price pays the farmer, the rate pays whoever carries it on.
   */
  const [transport, setTransport] = useState<Record<string, string>>({});
  const [destination, setDestination] = useState('');
  const set = (facilityId: string, gradeId: string, value: string) =>
    setTyped((previous) => ({
      ...previous,
      [cellKey(facilityId, gradeId)]: { facilityId, gradeId, value },
    }));

  /**
   * The floor price for a coffee form, if the regulator's has been recorded.
   * Latest first is how the API orders them, so the first match is in force.
   */
  const floorFor = (form: string): ReferencePrice | null =>
    references.value.find((r) => r.coffee_form === form) ?? null;

  /**
   * Transport is only offered to somebody who may set it: it is a different
   * permission from pricing, and its endpoints would refuse anyone else. Where
   * they may not, the grid is grades alone, exactly as before.
   */
  const canSetTransport = user.canOrgWide('transport.rates.manage');

  const facilities = useResource<Facility[]>(
    () => (canSetTransport ? api.all<Facility>('/facilities') : Promise.resolve([])),
    [],
    [canSetTransport],
  );
  const rates = useResource<TransportRate[]>(
    () =>
      canSetTransport && seasonId
        ? api.items<TransportRate>(`/sessions/${seasonId}/transport-rates`)
        : Promise.resolve([]),
    [],
    [canSetTransport, seasonId],
  );

  /** The washing stations a site's load can be sent on to. */
  const stations = washingStations(facilities.value);
  // With one station there is nothing to choose, so it is chosen.
  const station = destination || (stations.length === 1 ? stations[0]!.id : '');

  const boardValue = board.value;
  const index = boardValue ? indexBoard(boardValue) : null;
  const currency = boardValue?.currency ?? '';
  const grades = boardValue ? priceableGrades(boardValue) : [];

  /** The price in force for a cell, as it sits in the input: '' where none is. */
  const inForceAt = (facilityId: string, gradeId: string): string => {
    const cell = index?.at(facilityId, gradeId, terms);
    return cell ? editableAmount(cell.price_per_kg, currency) : '';
  };

  /**
   * The transport rate in force for a site, as it sits in the input.
   *
   * Only the simple shape this column sets is matched: the whole site, any
   * vehicle, per kilo, on to the chosen station. A rate narrowed to a zone or a
   * vehicle is an exception that belongs on the transport screen, and is left
   * alone here rather than being silently overwritten.
   */
  const rateInForceAt = (facilityId: string): string => {
    const match = rates.value.find(
      (r) =>
        r.status === 'approved' &&
        r.facility_id === facilityId &&
        r.leg === 'site_to_station' &&
        r.coffee_form === 'cherry' &&
        r.zone === null &&
        r.vehicle_type === null &&
        r.model === 'per_kg' &&
        (station === '' || r.destination_facility_id === station),
    );
    return match ? editableAmount(match.rate, currency) : '';
  };

  /** The transport rates actually edited away from what is in force. */
  const rateChanges = (boardValue?.sites ?? []).flatMap((site) => {
    const override = transport[site.facility_id];
    if (override === undefined || override.trim() === '') return [];
    if (sameAmount(override, rateInForceAt(site.facility_id))) return [];
    return [{ facilityId: site.facility_id, value: override.trim() }];
  });

  /**
   * The cells worth sending: changed from what is in force, and not cleared.
   *
   * Clearing a cell is treated as "leave this price alone", not as a change —
   * the API has no way to retract a price in force, and an empty string is not
   * a price it would accept.
   */
  const changes: Cell[] = (boardValue?.sites ?? []).flatMap((site) =>
    grades.flatMap((grade) => {
      const override = typed[cellKey(site.facility_id, grade.id)]?.value;
      if (override === undefined || override.trim() === '') return [];
      if (sameAmount(override, inForceAt(site.facility_id, grade.id))) return [];
      return [{ facilityId: site.facility_id, gradeId: grade.id, value: override }];
    }),
  );

  const form = useForm<{
    deferred_due_days: string;
    effective_from: string;
    notes: string;
  }>({
    initial: {
      deferred_due_days: '',
      effective_from: '',
      notes: '',
    },
    rules: {
      deferred_due_days: [pattern(/^\d{1,3}$/, 'A whole number of days, up to 730.')],
      notes: [maxLength(500)],
    },
    onSubmit: async (v) => {
      setFailure('');
      if (!seasonId) {
        setFailure('Choose a season first.');
        return;
      }
      if (changes.length === 0 && rateChanges.length === 0) {
        setFailure(
          'Nothing has changed. Edit a price or a transport rate so it differs from what is in force.',
        );
        return;
      }
      if (rateChanges.length > 0 && !station) {
        setFailure(
          stations.length === 0
            ? 'A transport rate needs the washing station the load goes to, and this organization has none yet. Add one on the Washing stations page first, or clear the transport column.'
            : 'Choose the washing station these loads go to.',
        );
        return;
      }
      const badRate = rateChanges.find((r) => !AMOUNT_PATTERN.test(r.value));
      if (badRate) {
        setFailure(
          `"${badRate.value}" is not a transport rate. Use digits and at most two decimals.`,
        );
        return;
      }
      if (terms === 'deferred') {
        const days = Number(v.deferred_due_days);
        if (!v.deferred_due_days.trim() || !Number.isInteger(days) || days < 1 || days > 730) {
          return {
            kind: 'required',
            message: 'A deferred price needs the number of days until the farmer is paid.',
            field: 'deferred_due_days' as const,
          };
        }
      }
      // An unparseable date would throw on the way to RFC 3339, which inside a
      // submit handler means the form silently does nothing.
      let effectiveFrom: string | undefined;
      if (v.effective_from.trim() !== '') {
        const rfc = toRfc3339(v.effective_from);
        if (rfc === null) {
          return {
            kind: 'invalid',
            message: 'That is not a date and time. Use something like 2026-03-01T08:00.',
            field: 'effective_from' as const,
          };
        }
        effectiveFrom = rfc;
      }

      // Every price is checked before any is sent, because the API saves the
      // batch or none of it: one bad cell would otherwise lose the whole grid.
      const bad = changes.find((cell) => !AMOUNT_PATTERN.test(cell.value.trim()));
      if (bad) {
        setFailure(
          `"${bad.value}" is not a price. Use digits and at most two decimals, like 600 or 600.50.`,
        );
        return;
      }

      const entries = changes.map((cell) => {
        return {
          facility_id: cell.facilityId,
          grade_id: cell.gradeId,
          payment_terms: terms,
          price_per_kg: cell.value.trim(),
          ...(terms === 'deferred' ? { deferred_due_days: Number(v.deferred_due_days) } : {}),
          ...(effectiveFrom ? { effective_from: effectiveFrom } : {}),
          ...(v.notes.trim() ? { notes: v.notes.trim() } : {}),
        };
      });

      // Transport goes first and on its own request: the two are different
      // endpoints, so there is no transaction spanning both. Doing the smaller
      // one first means a failure there leaves nothing half-done, and a failure
      // afterwards is reported rather than hidden — the grid only ever submits
      // what still differs, so retrying sends exactly what did not land.
      let ratesSaved = 0;
      let ratesPending = false;
      if (rateChanges.length > 0) {
        try {
          const savedRates = await api.post<{ items: TransportRate[] }>(
            `/sessions/${seasonId}/transport-rates`,
            {
              entries: rateChanges.map((r) => ({
                facility_id: r.facilityId,
                coffee_form: 'cherry',
                model: 'per_kg',
                rate: r.value,
                payer: 'cooperative',
                leg: 'site_to_station',
                destination_facility_id: station,
                ...(v.notes.trim() ? { notes: v.notes.trim() } : {}),
              })),
            },
          );
          ratesSaved = rateChanges.length;
          // A rate waits unless the organization has approval turned off, in
          // which case it is already in force — which decides where to land.
          ratesPending = (savedRates.items ?? []).some((r) => r.status === 'pending_approval');
        } catch (e) {
          setFailure(`The transport rates were refused, so nothing was saved: ${errorMessage(e)}`);
          return;
        }
      }
      if (entries.length === 0) {
        // Transport alone was changed. Something still waiting is reviewed on
        // the rates screen; a rate already in force reads on the board.
        router.push(withSeason(ratesPending ? '/pricing/transport' : '/pricing', seasonId));
        return;
      }

      try {
        const saved = await api.post<{ items: Price[] }>(`/sessions/${seasonId}/prices`, {
          entries,
        });
        // Where everything was approved on save there is nothing to review, so
        // the board — which now shows these prices — is the useful place to
        // land. Anything still pending goes to the approvals queue.
        const pending = (saved.items ?? []).some((pr) => pr.status === 'pending_approval');
        if (pending) {
          router.push(withSeason('/pricing/approvals', seasonId));
        } else {
          // Prices are in force. A rate still waiting is the one thing left to
          // do, so that is where to go rather than the board.
          router.push(withSeason(ratesPending ? '/pricing/transport' : '/pricing', seasonId));
        }
        return;
      } catch (e) {
        setFailure(
          ratesSaved > 0
            ? `${ratesSaved} transport ${ratesSaved === 1 ? 'rate was' : 'rates were'} saved, but the prices were refused: ${errorMessage(e)}`
            : errorMessage(e),
        );
        return;
      }
    },
  });

  const deferred = terms === 'deferred';
  /** Everything the one button saves, so it counts together. */
  const totalChanges = changes.length + rateChanges.length;

  return (
    <>
      <PageHeader
        title="Set prices"
        subtitle={
          immediate
            ? 'These take effect as soon as you save them, because this organization does not require a second approver.'
            : 'Every price typed here becomes a proposal that somebody else approves. Nothing reaches the field until it is approved.'
        }
      >
        {seasonId ? (
          <LinkButton href={withSeason('/pricing', seasonId)} variant="ghost">
            Back to prices
          </LinkButton>
        ) : null}
      </PageHeader>

      {seasons.isLoading ? (
        <Loading label="Loading seasons…" />
      ) : seasons.error ? (
        <Banner kind="danger">{errorMessage(seasons.error)}</Banner>
      ) : !seasons.selected ? (
        <Empty
          title="No season to price"
          hint="Prices belong to a buying season. Create or choose one first."
        >
          <LinkButton href="/seasons" variant="secondary">
            Seasons
          </LinkButton>
        </Empty>
      ) : seasons.selected.status !== 'draft' && seasons.selected.status !== 'open' ? (
        <div className="flex flex-col gap-4">
          <Card>
            <SeasonPicker
              seasons={seasons.seasons}
              selectedId={seasonId}
              onSelect={seasons.select}
            />
          </Card>
          <Banner kind="warn">
            Prices can only be set for a draft or open season. Reopen this one first, or choose
            another.
          </Banner>
        </div>
      ) : (
        <form onSubmit={form.submit} className="flex flex-col gap-5" noValidate>
          <Card>
            <SeasonPicker
              seasons={seasons.seasons}
              selectedId={seasonId}
              onSelect={seasons.select}
            />
          </Card>

          <Card heading="How the farmer is paid">
            <div className="grid max-w-2xl gap-4 sm:grid-cols-2">
              <div className="flex flex-col gap-1.5">
                <label htmlFor="payment-terms" className="text-sm font-semibold text-ink">
                  Payment terms
                </label>
                <select
                  id="payment-terms"
                  value={terms}
                  onChange={(e) => setTerms(e.target.value as PaymentTerms)}
                  aria-describedby="payment-terms-hint"
                  className="w-full rounded-field border border-line bg-white px-3 py-2.5 text-[15px] text-ink"
                >
                  {PAYMENT_TERMS.map((o) => (
                    <option key={o.value} value={o.value}>
                      {o.label}
                    </option>
                  ))}
                </select>
                <p id="payment-terms-hint" className="text-sm text-muted">
                  A deferred price is the higher one a farmer gets for letting the cooperative pay
                  later. The two are priced separately, so the grid below reads against whichever is
                  chosen here.
                </p>
              </div>
              {deferred ? (
                <TextField
                  field={form.field('deferred_due_days')}
                  label="Paid within (days)"
                  inputMode="numeric"
                  placeholder="30"
                  hint="How long after the delivery the farmer is paid. Up to 730."
                />
              ) : null}
              <TextField
                field={form.field('effective_from')}
                label="In force from"
                type="datetime-local"
                hint="Leave empty to apply as soon as it is approved. A price never takes effect before approval."
              />
              <TextField
                field={form.field('notes')}
                label="Note for the approver"
                placeholder="Agreed at the board meeting of…"
              />
            </div>
          </Card>

          {board.isLoading ? (
            <Loading label="Loading the current prices…" />
          ) : board.error ? (
            <Banner kind="danger">{errorMessage(board.error)}</Banner>
          ) : board.value ? (
            <Grid
              board={board.value}
              typed={typed}
              terms={terms}
              inForceAt={inForceAt}
              transport={canSetTransport ? transport : null}
              rateInForceAt={rateInForceAt}
              onSetTransport={(facilityId, value) =>
                setTransport((previous) => ({ ...previous, [facilityId]: value }))
              }
              onSet={set}
              onSetAll={(gradeId, value) => {
                // "All sites" writes the same value into every row, which is
                // what makes it global: a site is then changed by editing that
                // site, and the shared box goes blank to show they differ.
                setTyped((previous) => {
                  const next = { ...previous };
                  for (const site of board.value?.sites ?? []) {
                    next[cellKey(site.facility_id, gradeId)] = {
                      facilityId: site.facility_id,
                      gradeId,
                      value,
                    };
                  }
                  return next;
                });
              }}
              onSetAllTransport={(value) => {
                setTransport((previous) => {
                  const next = { ...previous };
                  for (const site of board.value?.sites ?? []) {
                    next[site.facility_id] = value;
                  }
                  return next;
                });
              }}
              floorFor={floorFor}
            />
          ) : null}

          {canSetTransport ? (
            <Card heading="Transport on to the washing station">
              {stations.length === 0 ? (
                <Banner kind="warn">
                  The transport column needs a washing station to send the load to, and this
                  organization has none yet. Add one on the Washing stations page and the column
                  starts working.
                </Banner>
              ) : (
                <div className="flex flex-col gap-3">
                  <div className="max-w-md">
                    <label htmlFor="station" className="text-sm font-semibold text-ink">
                      Washing station
                    </label>
                    <select
                      id="station"
                      value={station}
                      onChange={(e) => setDestination(e.target.value)}
                      aria-describedby="station-hint"
                      className="mt-1.5 w-full rounded-field border border-line bg-white px-3 py-2.5 text-[15px] text-ink"
                    >
                      {stations.length > 1 ? <option value="">Choose a station…</option> : null}
                      {stations.map((f) => (
                        <option key={f.id} value={f.id}>
                          {f.name} ({f.code})
                        </option>
                      ))}
                    </select>
                  </div>
                  <p id="station-hint" className="text-sm text-muted">
                    Where each site&rsquo;s load is carried. The transport column sets a rate per
                    kilo for that journey, paid by the cooperative on the weight the station
                    records. A rate for one vehicle, or for a farmer bringing coffee in, is set on
                    the{' '}
                    <Link
                      href={withSeason('/pricing/transport', seasonId)}
                      className="font-semibold text-brand-dark underline"
                    >
                      transport screen
                    </Link>
                    .
                  </p>
                </div>
              )}
            </Card>
          ) : null}

          {immediate ? (
            <Banner kind="info">
              Prices and transport rates take effect as soon as you save. A price below the
              regulator&rsquo;s floor is the exception: it still waits for a deliberate
              confirmation, so if one of yours is under the floor you will be taken to the approvals
              screen for it. No floor applies to transport.
            </Banner>
          ) : null}

          {failure ? <Banner kind="danger">{failure}</Banner> : null}

          <div className="flex items-center gap-3">
            <Button type="submit" busy={form.submitting}>
              {totalChanges === 0
                ? immediate
                  ? 'Save prices'
                  : 'Propose prices'
                : `${immediate ? 'Save' : 'Propose'} ${totalChanges} ${
                    totalChanges === 1 ? 'change' : 'changes'
                  }`}
            </Button>
            {totalChanges === 0 ? (
              <span className="text-sm text-muted">
                Edit a price or a transport rate to propose it. The grid shows what is in force.
              </span>
            ) : rateChanges.length > 0 && changes.length > 0 ? (
              <span className="text-sm text-muted">
                {`${changes.length} ${changes.length === 1 ? 'price' : 'prices'} and ${rateChanges.length} transport ${rateChanges.length === 1 ? 'rate' : 'rates'}.`}
              </span>
            ) : null}
            <LinkButton href={withSeason('/pricing', seasonId)} variant="ghost">
              Cancel
            </LinkButton>
          </div>
        </form>
      )}
    </>
  );
}

/**
 * The site × grade grid of price inputs.
 *
 * Each cell shows what is in force underneath what is being typed, so the user
 * is always comparing against the current price rather than remembering it. A
 * price below the regulator's floor is flagged as it is typed: the API will
 * still accept the proposal, but approving it then needs a deliberate
 * confirmation, and finding that out now is better than at the approval step.
 */
function Grid({
  board,
  typed,
  terms,
  inForceAt,
  transport,
  rateInForceAt,
  onSetTransport,
  onSet,
  onSetAll,
  onSetAllTransport,
  floorFor,
}: {
  board: PriceBoard;
  typed: Typed;
  terms: PaymentTerms;
  inForceAt: (facilityId: string, gradeId: string) => string;
  /** The transport rate typed per site, or null where it is not offered. */
  transport: Record<string, string> | null;
  rateInForceAt: (facilityId: string) => string;
  onSetTransport: (facilityId: string, value: string) => void;
  onSet: (facilityId: string, gradeId: string, value: string) => void;
  /** Sets one grade's price at every site at once. */
  onSetAll: (gradeId: string, value: string) => void;
  /** Sets the transport rate at every site at once. */
  onSetAllTransport: (value: string) => void;
  floorFor: (coffeeForm: string) => ReferencePrice | null;
}) {
  const index = indexBoard(board);
  // The dry mill's green grades are never bought from a farmer, so there is
  // nothing to propose for them in a buying season.
  const grades = priceableGrades(board);

  if (board.sites.length === 0) {
    return (
      <Empty
        title="No site in this season"
        hint="Add the collection sites to the season before pricing them."
      />
    );
  }
  if (grades.length === 0) {
    return (
      <Empty
        title="No grades to price"
        hint={
          board.grades.length === 0
            ? 'A price is set per grade, so the grades come first.'
            : 'The only grades defined are graded at the dry mill. A season buys from farmers, so it needs a cherry or parchment grade.'
        }
      >
        <LinkButton href="/grades" variant="secondary">
          Grades
        </LinkButton>
      </Empty>
    );
  }

  return (
    <Card padded={false}>
      <p className="px-4 pt-4 text-sm text-muted">
        Type a price in <strong>All sites</strong> to set it everywhere, then change a single site
        below where it differs. The figure under each box is what is in force now, and only the
        boxes you change are proposed.
      </p>
      <Table
        caption={`New ${terms === 'deferred' ? 'deferred' : 'paid-now'} price per site and grade`}
      >
        <thead>
          <tr>
            <th scope="col" className={TH}>
              Site
            </th>
            {transport ? (
              <th scope="col" className={TH}>
                Transport
                <span className="block font-normal normal-case">per kg, to the station</span>
              </th>
            ) : null}
            {grades.map((grade) => (
              <GradeHeader
                key={grade.id}
                grade={grade}
                currency={board.currency}
                floor={floorFor(grade.coffee_form)}
              />
            ))}
          </tr>
        </thead>
        <tbody>
          {/*
            One value for every site, which is how a cooperative usually prices:
            the same price at each, and then an exception where a site differs.
            It holds no state of its own — it shows what every row already agrees
            on, so editing one site empties it rather than letting the two drift.
          */}
          <tr className="bg-brand-soft/40">
            <th scope="row" className={`${TD} font-bold text-ink`}>
              All sites
              <span className="block text-xs font-normal text-muted">
                applies to every site below
              </span>
            </th>
            {transport ? (
              <td className={TD}>
                <input
                  aria-label="Transport rate per kg at every site"
                  inputMode="decimal"
                  value={sharedAmount(
                    board.sites.map(
                      (s) => transport[s.facility_id] ?? rateInForceAt(s.facility_id),
                    ),
                  )}
                  placeholder="—"
                  onChange={(e) => onSetAllTransport(e.target.value)}
                  className="w-28 rounded-field border border-line bg-white px-2 py-1.5 text-[15px] font-semibold text-ink"
                />
              </td>
            ) : null}
            {grades.map((grade) => (
              <td key={grade.id} className={TD}>
                <input
                  aria-label={`Price per kg for ${grade.name} at every site`}
                  inputMode="decimal"
                  value={sharedAmount(
                    board.sites.map((s) =>
                      valueAt(typed, s.facility_id, grade.id, inForceAt(s.facility_id, grade.id)),
                    ),
                  )}
                  placeholder="—"
                  onChange={(e) => onSetAll(grade.id, e.target.value)}
                  className="w-28 rounded-field border border-line bg-white px-2 py-1.5 text-[15px] font-semibold text-ink"
                />
              </td>
            ))}
          </tr>
          {board.sites.map((site) => (
            <tr key={site.facility_id}>
              <SiteCell site={site} />
              {transport ? (
                <TransportCell
                  site={site}
                  value={transport[site.facility_id] ?? rateInForceAt(site.facility_id)}
                  inForce={rateInForceAt(site.facility_id)}
                  currency={board.currency}
                  onSet={(value) => onSetTransport(site.facility_id, value)}
                />
              ) : null}
              {grades.map((grade) => {
                const inForce = index.at(site.facility_id, grade.id, terms);
                const baseline = inForceAt(site.facility_id, grade.id);
                const value = valueAt(typed, site.facility_id, grade.id, baseline);
                const floor = floorFor(grade.coffee_form);
                const below =
                  value.trim() !== '' && floor && isBelow(value.trim(), floor.price_per_kg);
                // Edited away from what is in force, so it would be proposed.
                const changed = value.trim() !== '' && !sameAmount(value, baseline);
                const cellId = `price-${site.facility_id}-${grade.id}`;
                return (
                  <td key={grade.id} className={TD}>
                    <input
                      // The grid has no visible per-cell label, so the site and
                      // grade are spoken instead.
                      aria-label={`${terms === 'deferred' ? 'Deferred price' : 'Price'} per kg for ${grade.name} at ${site.facility_name}`}
                      // Not aria-invalid: a price below the floor is a legal
                      // proposal that the API accepts and makes the approver
                      // confirm. Calling it invalid would be a different claim.
                      aria-describedby={`${cellId}-now${below ? ` ${cellId}-floor` : ''}`}
                      inputMode="decimal"
                      value={value}
                      placeholder={
                        inForce ? formatPrice(inForce.price_per_kg, board.currency) : '—'
                      }
                      onChange={(e) => onSet(site.facility_id, grade.id, e.target.value)}
                      className={`w-28 rounded-field border px-2 py-1.5 text-[15px] text-ink ${
                        below
                          ? 'border-warn bg-warn-soft/40'
                          : changed
                            ? 'border-brand bg-brand-soft/40 font-semibold'
                            : 'border-line bg-white'
                      }`}
                    />
                    <span id={`${cellId}-now`} className="mt-1 block text-xs text-muted">
                      {/* Says what the proposal would replace, so a changed cell
                          shows both the old price and that it is a change. */}
                      {!inForce
                        ? 'no price yet'
                        : changed
                          ? `was ${formatPrice(inForce.price_per_kg, board.currency)} (v${inForce.version})`
                          : `in force (v${inForce.version})`}
                    </span>
                    {below && floor ? (
                      <span
                        id={`${cellId}-floor`}
                        className="block text-xs font-semibold text-warn"
                      >
                        {`below the ${floor.source} floor of ${formatPrice(floor.price_per_kg, board.currency)}`}
                      </span>
                    ) : null}
                  </td>
                );
              })}
            </tr>
          ))}
        </tbody>
      </Table>
    </Card>
  );
}

/** A grade's column heading, with its floor price if one is recorded. */
function GradeHeader({
  grade,
  currency,
  floor,
}: {
  grade: BoardGrade;
  currency: string;
  floor: ReferencePrice | null;
}) {
  return (
    <th scope="col" className={TH}>
      {grade.name}
      <span className="block font-normal normal-case">
        {grade.code} · {labelFor(COFFEE_FORMS, grade.coffee_form)}
      </span>
      {floor ? (
        <span className="block font-normal normal-case">
          {`floor ${formatPrice(floor.price_per_kg, currency)}`}
        </span>
      ) : null}
    </th>
  );
}

/**
 * What it costs to carry this site's load on to the washing station.
 *
 * One number, because that is the whole of it for this leg: the cooperative
 * always pays it, there is no zone (a zone says where a farmer is), and the
 * rate is per kilo of the weight the station records. Anything more unusual —
 * a rate for one vehicle, or for a farmer's trip in — is set on the transport
 * screen rather than crowding this grid.
 */
function TransportCell({
  site,
  value,
  inForce,
  currency,
  onSet,
}: {
  site: BoardSite;
  value: string;
  inForce: string;
  currency: string;
  onSet: (value: string) => void;
}) {
  const changed = value.trim() !== '' && !sameAmount(value, inForce);
  const id = `transport-${site.facility_id}`;
  return (
    <td className={TD}>
      <input
        aria-label={`Transport rate per kg from ${site.facility_name} to the washing station`}
        aria-describedby={`${id}-now`}
        inputMode="decimal"
        value={value}
        placeholder={inForce || '—'}
        onChange={(e) => onSet(e.target.value)}
        className={`w-28 rounded-field border px-2 py-1.5 text-[15px] text-ink ${
          changed ? 'border-brand bg-brand-soft/40 font-semibold' : 'border-line bg-white'
        }`}
      />
      <span id={`${id}-now`} className="mt-1 block text-xs text-muted">
        {inForce === ''
          ? 'no rate yet'
          : changed
            ? `was ${formatPrice(inForce, currency)}`
            : 'in force'}
      </span>
    </td>
  );
}

/** A site's row heading, saying whether it is actually buying. */
function SiteCell({ site }: { site: BoardSite }) {
  return (
    <th scope="row" className={`${TD} font-semibold text-ink`}>
      {site.facility_name}
      <span className="block text-xs font-normal text-muted">
        {site.site_status === 'open' ? 'Buying' : labelFor(SITE_STATUSES, site.site_status)}
      </span>
    </th>
  );
}
