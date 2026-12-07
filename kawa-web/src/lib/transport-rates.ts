/**
 * Reading the transport rates a season has, per site.
 *
 * A transport rate is a price like any other here — versioned, approved
 * four-eyes, never retroactive — but it is not one number per cell the way a
 * coffee price is. It carries how it is charged (per kilo, per sack, per trip,
 * or per kilo with a floor), who pays it, and optionally a zone within the site
 * or a particular vehicle. So the screens show a rate as a sentence rather than
 * a figure, and that sentence is built here rather than in a page.
 *
 * The API narrows a lookup from the most specific match down: a rate for a zone
 * and a vehicle beats one for the zone, which beats one for the whole site.
 * This file mirrors that ordering so a list reads the way a lookup resolves.
 */
import {
  RATE_MODELS,
  RATE_PAYERS,
  VEHICLE_TYPES,
  labelFor,
  type TransportLeg,
  type TransportRate,
} from './models';
import { formatPrice } from './money';

/** The rates in force, newest version first within each distinct rate. */
export interface RateGroup {
  facilityId: string;
  facilityCode: string;
  coffeeForm: string;
  leg: TransportLeg;
  /** Null covers the whole site. */
  zone: string | null;
  /** Null covers any vehicle. */
  vehicleType: string | null;
  /** Newest version first. */
  versions: TransportRate[];
}

/**
 * What makes two rows versions of the same rate: everything the API's unique
 * key covers except the version itself.
 */
function rateKey(r: TransportRate): string {
  return [r.facility_id, r.coffee_form, r.leg, r.zone ?? '', r.vehicle_type ?? ''].join('\u0000');
}

/**
 * Groups every version into the distinct rates they belong to, ordered the way
 * a lookup resolves: whole-site rates first, then narrower ones, so a reader
 * sees the general case before its exceptions.
 */
export function groupRates(rates: TransportRate[]): RateGroup[] {
  const groups = new Map<string, RateGroup>();
  for (const rate of rates) {
    const key = rateKey(rate);
    let group = groups.get(key);
    if (!group) {
      group = {
        facilityId: rate.facility_id,
        facilityCode: rate.facility_code,
        coffeeForm: rate.coffee_form,
        leg: rate.leg,
        zone: rate.zone,
        vehicleType: rate.vehicle_type,
        versions: [],
      };
      groups.set(key, group);
    }
    group.versions.push(rate);
  }
  for (const group of groups.values()) {
    group.versions.sort((a, b) => b.version - a.version);
  }
  return [...groups.values()].sort(
    (a, b) =>
      a.facilityCode.localeCompare(b.facilityCode) ||
      a.leg.localeCompare(b.leg) ||
      a.coffeeForm.localeCompare(b.coffeeForm) ||
      // Null sorts first: the rate covering the whole site, then its exceptions.
      Number(a.zone !== null) - Number(b.zone !== null) ||
      (a.zone ?? '').localeCompare(b.zone ?? '') ||
      Number(a.vehicleType !== null) - Number(b.vehicleType !== null) ||
      (a.vehicleType ?? '').localeCompare(b.vehicleType ?? ''),
  );
}

/** The version of a rate that is approved and in force, if any. */
export function inForce(group: RateGroup): TransportRate | null {
  return group.versions.find((v) => v.status === 'approved') ?? null;
}

/**
 * The rate as money, in words: "15 RWF/kg", "500 RWF/trip", or the per-kilo
 * rate with its floor. The model decides the unit, which is why a bare figure
 * would be ambiguous on screen.
 */
export function rateAmount(rate: TransportRate): string {
  const amount = formatPrice(rate.rate, rate.currency);
  const unit =
    rate.model === 'per_kg' || rate.model === 'per_kg_with_min'
      ? 'kg'
      : rate.model === 'per_sack'
        ? 'sack'
        : 'trip';
  const base = `${amount} ${rate.currency}/${unit}`;
  if (rate.model !== 'per_kg_with_min' || rate.minimum_per_trip === null) return base;
  return `${base}, at least ${formatPrice(rate.minimum_per_trip, rate.currency)} a trip`;
}

/** Who pays, in words, including the share when it is split. */
export function ratePayer(rate: TransportRate): string {
  if (rate.payer !== 'split' || rate.farmer_share_percent === null) {
    return labelFor(RATE_PAYERS, rate.payer);
  }
  // The stored share is the farmer's; the cooperative carries the remainder.
  return `Farmer pays ${rate.farmer_share_percent}%, cooperative the rest`;
}

/** What the rate covers: the whole site and any vehicle unless it says otherwise. */
export function rateScope(rate: TransportRate): string {
  const parts: string[] = [rate.zone ? `Zone ${rate.zone}` : 'Whole site'];
  parts.push(
    rate.vehicle_type
      ? `by ${labelFor(VEHICLE_TYPES, rate.vehicle_type).toLowerCase()}`
      : 'any vehicle',
  );
  return parts.join(', ');
}

/** The whole rate in one line, for a table cell or a confirmation. */
export function describeRate(rate: TransportRate): string {
  return `${rateAmount(rate)} — ${labelFor(RATE_MODELS, rate.model).toLowerCase()}, ${ratePayer(
    rate,
  ).toLowerCase()}`;
}

/**
 * Sites in the season with no approved farm-to-site rate for a coffee form.
 *
 * Unlike a missing coffee price this does not block a delivery: the API only
 * needs a rate when a transporter's fee is worked out, so a site whose farmers
 * all walk their own coffee in never needs one. It is reported as something to
 * look at, not as something broken.
 */
export interface RateGap {
  facilityId: string;
  facilityName: string;
}

export function sitesWithoutRate(
  sites: { facility_id: string; facility_name: string; site_status: string }[],
  rates: TransportRate[],
  coffeeForm: string,
): RateGap[] {
  const covered = new Set(
    rates
      .filter(
        (r) => r.status === 'approved' && r.leg === 'farm_to_site' && r.coffee_form === coffeeForm,
      )
      .map((r) => r.facility_id),
  );
  return sites
    .filter((s) => s.site_status === 'open' && !covered.has(s.facility_id))
    .map((s) => ({ facilityId: s.facility_id, facilityName: s.facility_name }));
}

/**
 * The washing stations a site's load can be carried to.
 *
 * A season holds collection sites — the API refuses to add any other kind — so
 * the destination of a site-to-station rate is never among them. It has to come
 * from the facility list, and the API rejects a destination that is not an
 * active washing station, which is what this filters to.
 */
export function washingStations<T extends { type: string; status: string }>(facilities: T[]): T[] {
  return facilities.filter((f) => f.type === 'washing_station' && f.status === 'active');
}
