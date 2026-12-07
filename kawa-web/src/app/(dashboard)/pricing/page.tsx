'use client';

import Link from 'next/link';

import { MillingFeeCard } from '@/components/dry-mill/milling-fee';
import { Guard } from '@/components/guards';
import { LinkButton } from '@/components/ui/button';
import { Banner, Card, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { SeasonPicker } from '@/components/ui/season-picker';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import {
  COFFEE_FORMS,
  COFFEE_FORM_PLACES,
  SITE_STATUSES,
  labelFor,
  type PriceBoard,
  type TransportRate,
} from '@/lib/models';
import { formatPrice } from '@/lib/money';
import { indexBoard, missingCells, priceableGrades, unpricedGrades } from '@/lib/pricing';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { seasonLabel } from '@/lib/seasons';
import { useSession } from '@/lib/session';
import { useSeasonChoice, withSeason } from '@/lib/use-season';

export default function PricingPage() {
  return (
    <Guard permissions={['pricing.view']}>
      <PriceBoardScreen />
      <MillingFeeCard />
    </Guard>
  );
}

/**
 * What a kilo of each grade is worth at each site right now.
 *
 * This is the screen the whole pricing feature exists for, and the one the
 * phones download: an agent at a scale is paying a farmer the number in this
 * grid. An empty cell is not a blank — it is a grade that site cannot buy,
 * because the API refuses a delivery with no approved price rather than falling
 * back to a default. So the gaps are called out above the grid, not left to be
 * noticed.
 */
function PriceBoardScreen() {
  const user = useSession();
  const seasons = useSeasonChoice();
  const seasonId = seasons.selected?.id ?? null;

  const board = useResource<PriceBoard | null>(
    () =>
      seasonId ? api.get<PriceBoard>(`/sessions/${seasonId}/price-board`) : Promise.resolve(null),
    null,
    [seasonId],
  );

  // Transport is its own permission, so the column appears only for somebody
  // the rates endpoint would answer.
  const canSeeTransport = user.canAny('transporter.read', 'transport.rates.manage');
  const rates = useResource<TransportRate[]>(
    () =>
      canSeeTransport && seasonId
        ? api.items<TransportRate>(`/sessions/${seasonId}/transport-rates`)
        : Promise.resolve([]),
    [],
    [canSeeTransport, seasonId],
  );

  const canPropose = user.can('pricing.create');
  const canApprove = user.canOrgWide('pricing.approve');

  return (
    <>
      <PageHeader
        title="Prices"
        subtitle="What a kilo of each grade is worth at each site. This is what the phones in the field apply."
      >
        {canPropose && seasonId ? (
          <LinkButton href={withSeason('/pricing/propose', seasonId)}>Set prices</LinkButton>
        ) : null}
        {/* With no season there is nothing to price, so the header still offers
            the step that comes first rather than standing empty. */}
        {!seasonId && user.can('session.create') ? (
          <LinkButton href="/seasons/new">New season</LinkButton>
        ) : null}
        {seasonId ? (
          <LinkButton href={withSeason('/pricing/approvals', seasonId)} variant="secondary">
            Proposals
          </LinkButton>
        ) : null}
        {seasonId ? (
          <LinkButton href={withSeason('/pricing/reference', seasonId)} variant="ghost">
            Floor prices
          </LinkButton>
        ) : null}
        {seasonId ? (
          <LinkButton href={withSeason('/pricing/history', seasonId)} variant="ghost">
            History
          </LinkButton>
        ) : null}
        {/* Reading transport rates is its own permission, not pricing.view, so
            the link only appears for somebody the API would let in. */}
        {seasonId && user.canAny('transporter.read', 'transport.rates.manage') ? (
          <LinkButton href={withSeason('/pricing/transport', seasonId)} variant="ghost">
            Transport
          </LinkButton>
        ) : null}
      </PageHeader>

      {seasons.isLoading ? (
        <Loading label="Loading seasons…" />
      ) : seasons.error ? (
        <Banner kind="danger">{errorMessage(seasons.error)}</Banner>
      ) : seasons.seasons.length === 0 ? (
        <SetUpPricing canCreateSeason={user.can('session.create')} />
      ) : (
        <div className="flex flex-col gap-5">
          <Card>
            <div className="flex flex-wrap items-center justify-between gap-3">
              <SeasonPicker
                seasons={seasons.seasons}
                selectedId={seasonId}
                onSelect={seasons.select}
              />
              {seasons.selected ? (
                <Link
                  href={`/seasons/detail?id=${seasons.selected.id}`}
                  className="text-sm font-semibold text-brand-dark underline"
                >
                  {seasonLabel(seasons.selected)}
                </Link>
              ) : null}
            </div>
          </Card>

          {!seasonId ? (
            <Banner kind="warn">That season is not in your list. Choose one above.</Banner>
          ) : board.isLoading ? (
            <Loading label="Loading the price board…" />
          ) : board.error ? (
            <Banner kind="danger">{errorMessage(board.error)}</Banner>
          ) : board.value ? (
            <Board
              board={board.value}
              rates={canSeeTransport ? rates.value : null}
              canApprove={canApprove}
              seasonId={seasonId}
            />
          ) : null}
        </div>
      )}
    </>
  );
}

/**
 * What to do when there is nothing to price yet.
 *
 * Prices hang off a season, a season needs collection sites, and a price is set
 * per grade — so on a fresh organization this screen has nothing to show and
 * nothing to submit. Rather than an empty page, it lays out the order the API
 * requires and points at the step that comes first.
 */
function SetUpPricing({ canCreateSeason }: { canCreateSeason: boolean }) {
  const steps = [
    {
      title: 'Create a buying season',
      detail:
        'A season holds the prices and says which sites are buying. Nothing can be priced without one.',
      href: '/seasons/new',
      label: 'New season',
      enabled: canCreateSeason,
    },
    {
      title: 'Check the grades',
      detail:
        'A price is set per grade. The grades bought from farmers — cherry, and parchment if you buy it — are the ones a season prices.',
      href: '/grades',
      label: 'Grades',
      enabled: true,
    },
    {
      title: 'Set a price for every grade at every site',
      detail:
        'A site can only buy a grade it has an approved price for. Somebody other than the proposer approves it before the field sees it.',
      href: '/pricing',
      label: null,
      enabled: true,
    },
  ];

  return (
    <Card heading="Nothing to price yet">
      <p className="mb-4 text-sm text-muted">
        {canCreateSeason
          ? 'Prices belong to a buying season, and there is none. Three steps, in this order:'
          : 'Prices belong to a buying season, and there is none. Someone who can create seasons has to go first:'}
      </p>
      <ol className="flex flex-col gap-3">
        {steps.map((step, i) => (
          <li
            key={step.title}
            className="flex flex-wrap items-start gap-3 rounded-field border border-line px-4 py-3"
          >
            <span
              className="mt-0.5 flex size-6 shrink-0 items-center justify-center rounded-full bg-brand-soft text-xs font-bold text-brand-dark"
              aria-hidden="true"
            >
              {i + 1}
            </span>
            <span className="flex-1">
              <span className="block font-semibold text-ink">{step.title}</span>
              <span className="block text-sm text-muted">{step.detail}</span>
            </span>
            {step.label && step.enabled ? (
              <LinkButton href={step.href} size="sm" variant={i === 0 ? 'primary' : 'ghost'}>
                {step.label}
              </LinkButton>
            ) : null}
          </li>
        ))}
      </ol>
    </Card>
  );
}

/** The grid itself, plus what is wrong with it. */
function Board({
  board,
  rates,
  canApprove,
  seasonId,
}: {
  board: PriceBoard;
  /** Null where this user may not see transport rates. */
  rates: TransportRate[] | null;
  canApprove: boolean;
  seasonId: string;
}) {
  const index = indexBoard(board);
  const gaps = missingCells(board);
  // A season buys from farmers at collection sites, so the dry mill's green
  // grades are not priced here even though the API sends them.
  const grades = priceableGrades(board);
  const notPriced = unpricedGrades(board);

  if (board.sites.length === 0) {
    return (
      <Empty
        title="No site in this season"
        hint="Add the collection sites to the season, then set their prices."
      >
        <LinkButton href={`/seasons/detail?id=${seasonId}`} variant="secondary">
          Open the season
        </LinkButton>
      </Empty>
    );
  }

  if (grades.length === 0) {
    return (
      <Empty
        title="No grades to price"
        hint={
          board.grades.length === 0
            ? 'A price is set per grade, so the coffee grades have to exist first.'
            : 'The only grades defined are graded at the dry mill. A season buys from farmers at collection sites, so it needs a cherry or parchment grade.'
        }
      >
        <LinkButton href="/grades" variant="secondary">
          Grades
        </LinkButton>
      </Empty>
    );
  }

  return (
    <div className="flex flex-col gap-5">
      {gaps.length > 0 ? (
        <Banner kind="danger">
          {`${gaps.length} site and grade ${gaps.length === 1 ? 'pair has' : 'pairs have'} no approved price, so that coffee cannot be bought there: ${summarise(gaps)}`}
        </Banner>
      ) : null}

      {board.pending_count > 0 ? (
        <Banner kind="warn">
          {`${board.pending_count} proposed ${board.pending_count === 1 ? 'price is' : 'prices are'} waiting for approval, and ${board.pending_count === 1 ? 'it is' : 'they are'} not in force yet.`}{' '}
          <Link href={withSeason('/pricing/approvals', seasonId)} className="font-bold underline">
            {canApprove ? 'Review them' : 'See them'}
          </Link>
        </Banner>
      ) : null}

      <Card padded={false}>
        <Table caption="Price in force per site and grade">
          <thead>
            <tr>
              <th scope="col" className={TH}>
                Site
              </th>
              {rates ? (
                <th scope="col" className={TH}>
                  Transport
                  <span className="block font-normal normal-case">per kg, to the station</span>
                </th>
              ) : null}
              {grades.map((g) => (
                <th key={g.id} scope="col" className={TH}>
                  {g.name}
                  <span className="block font-normal normal-case">
                    {g.code} · {labelFor(COFFEE_FORMS, g.coffee_form)}
                  </span>
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {board.sites.map((site) => (
              <tr key={site.facility_id}>
                <th scope="row" className={`${TD} font-semibold text-ink`}>
                  {site.facility_name}
                  <span className="block text-xs font-normal text-muted">
                    {site.site_status === 'open'
                      ? 'Buying'
                      : labelFor(SITE_STATUSES, site.site_status)}
                  </span>
                </th>
                {rates ? (
                  <td className={TD}>
                    {(() => {
                      // The plain whole-site, per-kilo rate on to a station,
                      // which is what the price grid sets. A narrower rate is
                      // an exception and reads on the transport screen.
                      const rate = rates.find(
                        (r) =>
                          r.status === 'approved' &&
                          r.facility_id === site.facility_id &&
                          r.leg === 'site_to_station' &&
                          r.zone === null &&
                          r.vehicle_type === null &&
                          r.model === 'per_kg',
                      );
                      if (!rate) {
                        return <span className="text-muted">—</span>;
                      }
                      return (
                        <>
                          <span className="font-semibold text-ink">
                            {formatPrice(rate.rate, board.currency)}
                          </span>
                          <span className="ml-1 text-xs text-muted">v{rate.version}</span>
                        </>
                      );
                    })()}
                  </td>
                ) : null}
                {grades.map((grade) => {
                  const paidNow = index.at(site.facility_id, grade.id);
                  const deferred = index.at(site.facility_id, grade.id, 'deferred');
                  return (
                    <td key={grade.id} className={TD}>
                      {paidNow ? (
                        <>
                          <span className="font-semibold text-ink">
                            {formatPrice(paidNow.price_per_kg, board.currency)}
                          </span>
                          <span className="ml-1 text-xs text-muted">v{paidNow.version}</span>
                          {paidNow.below_reference ? (
                            <span className="ml-1">
                              <Tag kind="warn">below floor</Tag>
                            </span>
                          ) : null}
                        </>
                      ) : site.site_status === 'open' ? (
                        <span className="font-semibold text-danger">No price</span>
                      ) : (
                        <span className="text-muted">—</span>
                      )}
                      {deferred ? (
                        <span className="block text-xs text-muted">
                          deferred {formatPrice(deferred.price_per_kg, board.currency)}
                          {deferred.deferred_due_days === null
                            ? ''
                            : ` · ${deferred.deferred_due_days}d`}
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

      <p className="text-sm text-muted">
        {`Prices in force at ${new Date(board.at).toLocaleString()}, in ${board.currency} per kilo. `}
        {index.hasDeferred
          ? 'A deferred price is the higher one a farmer gets for being paid later.'
          : 'No deferred prices are set in this season.'}
      </p>

      <p className="text-sm text-muted">
        A price here is what the farmer is paid. What it costs to carry the coffee is a transport
        rate, set per site alongside it.
      </p>

      {notPriced.length > 0 ? (
        <p className="text-sm text-muted">
          {`Not shown: ${notPriced.map((g) => g.code).join(', ')} — graded at the ${notPriced
            .map((g) => labelFor(COFFEE_FORM_PLACES, g.coffee_form).toLowerCase())
            .filter((place, i, all) => all.indexOf(place) === i)
            .join(' and ')}, not bought from farmers, so a season sets no price for them.`}
        </p>
      ) : null}
    </div>
  );
}

/** The first few gaps by name, so the warning says what to fix. */
function summarise(gaps: { facilityName: string; gradeName: string }[]): string {
  const shown = gaps.slice(0, 4).map((g) => `${g.gradeName} at ${g.facilityName}`);
  const rest = gaps.length - shown.length;
  return rest > 0 ? `${shown.join(', ')} and ${rest} more.` : `${shown.join(', ')}.`;
}
