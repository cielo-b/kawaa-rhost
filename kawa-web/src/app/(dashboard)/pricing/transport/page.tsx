'use client';

import { Guard } from '@/components/guards';
import { LinkButton } from '@/components/ui/button';
import { Banner, Card, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { SeasonPicker } from '@/components/ui/season-picker';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import {
  APPROVAL_STATUSES,
  COFFEE_FORMS,
  TRANSPORT_LEGS,
  labelFor,
  type Facility,
  type PriceBoard,
  type TransportRate,
} from '@/lib/models';
import { approvalTone } from '@/lib/pricing';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';
import {
  describeRate,
  groupRates,
  inForce,
  rateScope,
  sitesWithoutRate,
  washingStations,
} from '@/lib/transport-rates';
import { useBoardNames } from '@/lib/use-names';
import { useSeasonChoice, withSeason } from '@/lib/use-season';
import { ProposeRate } from './propose-rate';
import { PendingRates } from './pending';

/**
 * Reading transport rates needs `transporter.read` or `transport.rates.manage`
 * — not `pricing.view`, which is the coffee price permission. The API is the
 * authority; this only keeps the page out of the way of someone it would 403.
 */
const READ = ['transporter.read', 'transport.rates.manage'];

export default function TransportRatesPage() {
  return (
    <Guard permissions={READ}>
      <TransportRates />
    </Guard>
  );
}

/**
 * What it costs to move coffee, per site.
 *
 * This sits beside the coffee prices because it is the other half of what a
 * delivery costs the cooperative: the price pays the farmer, the rate pays
 * whoever carried it. Both are versioned, both are approved by a second person,
 * and both belong to a season.
 *
 * A rate is not one number per site, though, which is why this is a list rather
 * than a grid: it says how it is charged, who pays, and optionally a zone or a
 * vehicle it is limited to. The narrower ones are exceptions to the whole-site
 * rate above them, and the API resolves a lookup the same way round.
 */
function TransportRates() {
  const user = useSession();
  const seasons = useSeasonChoice();
  const seasonId = seasons.selected?.id ?? null;
  const canManage = user.canOrgWide('transport.rates.manage');

  const rates = useResource<TransportRate[]>(
    () =>
      seasonId
        ? api.items<TransportRate>(`/sessions/${seasonId}/transport-rates`)
        : Promise.resolve([]),
    [],
    [seasonId],
  );

  // The season's sites, for naming them and for spotting the ones with no rate.
  const board = useResource<PriceBoard | null>(
    () =>
      seasonId ? api.get<PriceBoard>(`/sessions/${seasonId}/price-board`) : Promise.resolve(null),
    null,
    [seasonId],
  );
  const names = useBoardNames(seasonId);

  /**
   * The organization's washing stations: where a site's load can be carried.
   * They are not in the season — a season holds collection sites — so they come
   * from the facility list.
   */
  const facilities = useResource<Facility[]>(
    () => (canManage ? api.all<Facility>('/facilities') : Promise.resolve([])),
    [],
    [canManage],
  );
  const stations = washingStations(facilities.value);

  const groups = groupRates(rates.value);
  const pending = rates.value.filter((r) => r.status === 'pending_approval');
  // Cherry is what farmers carry to a collection site, so that is the leg and
  // form a missing rate matters for.
  const gaps = sitesWithoutRate(board.value?.sites ?? [], rates.value, 'cherry');

  return (
    <>
      <PageHeader
        title="Transport rates"
        subtitle="What it costs to move coffee, per site. Set alongside the coffee price: one pays the farmer, the other pays whoever carried it."
      >
        {seasonId ? (
          <LinkButton href={withSeason('/pricing', seasonId)} variant="ghost">
            Coffee prices
          </LinkButton>
        ) : null}
      </PageHeader>

      {seasons.isLoading ? (
        <Loading label="Loading seasons…" />
      ) : seasons.error ? (
        <Banner kind="danger">{errorMessage(seasons.error)}</Banner>
      ) : !seasons.selected ? (
        <Empty title="No season" hint="A transport rate belongs to a buying season.">
          <LinkButton href="/seasons" variant="secondary">
            Seasons
          </LinkButton>
        </Empty>
      ) : (
        <div className="flex flex-col gap-5">
          <Card>
            <SeasonPicker
              seasons={seasons.seasons}
              selectedId={seasonId}
              onSelect={seasons.select}
            />
          </Card>

          {rates.isLoading || names.isLoading ? (
            <Loading label="Loading transport rates…" />
          ) : rates.error ? (
            <Banner kind="danger">{errorMessage(rates.error)}</Banner>
          ) : (
            <>
              {gaps.length > 0 ? (
                <Banner kind="warn">
                  {`No cherry rate for ${gaps.map((g) => g.facilityName).join(', ')}. ` +
                    'Deliveries are unaffected — a rate is only needed to work out a transporter’s fee — but a trip from there cannot be paid until one exists.'}
                </Banner>
              ) : null}

              {pending.length > 0 ? (
                <PendingRates rates={pending} names={names} onDecided={rates.reload} />
              ) : null}

              {groups.length === 0 ? (
                <Empty
                  title="No transport rate yet"
                  hint="Set one per site, for the coffee farmers bring in. A rate for a zone or a particular vehicle narrows it from there."
                />
              ) : (
                <Card heading="Rates in this season" padded={false}>
                  <Table caption="Transport rates per site">
                    <thead>
                      <tr>
                        <th scope="col" className={TH}>
                          Site
                        </th>
                        <th scope="col" className={TH}>
                          Journey
                        </th>
                        <th scope="col" className={TH}>
                          Coffee
                        </th>
                        <th scope="col" className={TH}>
                          Covers
                        </th>
                        <th scope="col" className={TH}>
                          Rate
                        </th>
                        <th scope="col" className={TH}>
                          Status
                        </th>
                      </tr>
                    </thead>
                    <tbody>
                      {groups.map((g) => {
                        // The approved version is what the field applies; the
                        // newest may still be waiting behind it.
                        const live = inForce(g);
                        const newest = g.versions[0]!;
                        const shown = live ?? newest;
                        return (
                          <tr
                            key={`${g.facilityId}-${g.coffeeForm}-${g.leg}-${g.zone}-${g.vehicleType}`}
                          >
                            <th scope="row" className={`${TD} font-semibold text-ink`}>
                              {names.siteName(g.facilityId, g.facilityCode)}
                            </th>
                            <td className={`${TD} text-xs`}>{labelFor(TRANSPORT_LEGS, g.leg)}</td>
                            <td className={TD}>{labelFor(COFFEE_FORMS, g.coffeeForm)}</td>
                            <td className={`${TD} text-xs text-muted`}>{rateScope(shown)}</td>
                            <td className={TD}>
                              <span className="font-semibold text-ink">{describeRate(shown)}</span>
                              <span className="block text-xs text-muted">
                                {`v${shown.version} · from ${new Date(
                                  shown.effective_from,
                                ).toLocaleDateString()}`}
                              </span>
                            </td>
                            <td className={TD}>
                              <Tag kind={approvalTone(shown.status)}>
                                {labelFor(APPROVAL_STATUSES, shown.status)}
                              </Tag>
                              {live && newest.status === 'pending_approval' ? (
                                <span className="mt-1 block text-xs text-warn">
                                  v{newest.version} waiting
                                </span>
                              ) : null}
                            </td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </Table>
                </Card>
              )}

              {canManage && seasonId ? (
                <ProposeRate
                  seasonId={seasonId}
                  sites={board.value?.sites ?? []}
                  stations={stations}
                  currency={seasons.selected.currency}
                  onProposed={rates.reload}
                />
              ) : null}
            </>
          )}
        </div>
      )}
    </>
  );
}
