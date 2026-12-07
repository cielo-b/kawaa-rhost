/** How the coffee's way from farmer to buyer reads, on screen and in a spreadsheet. */
import type { OversightTraceability } from './models';
import { formLabel } from './oversight';

export interface Step {
  label: string;
  kg: string;
  note?: string;
}

/** The way of the coffee in order, in two stages: cherry on its way in, then parchment going out. */
export function flowSteps(flow: OversightTraceability['flow']): {
  cherry: Step[];
  parchment: Step[];
} {
  const short = Number(flow.not_on_a_load_kg) < 0;
  return {
    cherry: [
      { label: 'Bought at collection sites', kg: flow.bought_at_sites_kg },
      { label: 'Bought at washing stations', kg: flow.bought_at_stations_kg },
      { label: 'Sent from collection sites', kg: flow.sent_kg },
      {
        label: short ? 'Sent beyond what was bought at sites' : 'Bought at sites, not on a load',
        kg: String(Math.abs(Number(flow.not_on_a_load_kg))),
      },
      { label: 'Received at stations', kg: flow.received_kg },
      { label: 'Lost on the way', kg: flow.lost_kg },
      { label: 'Still on the way', kg: flow.in_transit_kg },
      {
        label: 'Arrived without a slip',
        kg: flow.no_slip_kg,
        note: `${flow.no_slip_loads} ${flow.no_slip_loads === 1 ? 'load' : 'loads'}`,
      },
      { label: 'Cherry recorded as processed', kg: flow.cherry_processed_kg },
    ],
    parchment: [
      { label: 'Made from recorded cherry', kg: flow.parchment_from_known_cherry_kg },
      { label: 'Bagged with no cherry recorded', kg: flow.parchment_without_cherry_kg },
      { label: 'Sent to a dry mill', kg: flow.to_dry_mill_kg },
      { label: 'Sold', kg: flow.parchment_sold_kg },
      { label: 'Sent elsewhere', kg: flow.parchment_sent_elsewhere_kg },
      { label: 'Received at the dry mill', kg: flow.dry_mill_received_kg },
      { label: 'Short on arrival at the dry mill', kg: flow.dry_mill_short_kg },
      { label: 'Milled', kg: flow.milled_parchment_kg },
      { label: 'Green coffee made', kg: flow.green_made_kg },
      { label: 'Green coffee sold', kg: flow.green_sold_kg },
      { label: 'Green coffee sent elsewhere', kg: flow.green_sent_kg },
      { label: 'In stock now', kg: flow.parchment_in_stock_kg },
      { label: 'Coffee added to stock by hand (any form)', kg: flow.added_by_hand_kg },
    ],
  };
}

const LOSS_STATUS: Record<string, string> = {
  flagged: 'Waiting for a decision',
  normal_loss: 'Accepted as normal loss',
  transporter_liable: 'Transporter liable',
  accepted: 'Accepted',
  pending: 'Waiting for a decision',
  rejected: 'Rejected',
};

export const statusLabel = (status: string) => LOSS_STATUS[status] ?? status;

export function traceRows(t: OversightTraceability, heading: string[]): string[][] {
  const rows: string[][] = [heading];
  const section = (title: string, ...lines: string[][]) => rows.push([], [title], ...lines);
  const { cherry, parchment } = flowSteps(t.flow);
  const step = (s: Step) => [s.label, s.kg, s.note ?? ''];
  section('Cherry (kg)', ...cherry.map(step));
  section('Dry parchment and milling (kg)', ...parchment.map(step));
  section(
    'Cherry used per kilo of parchment',
    ['Grade', 'Cherry kg', 'Parchment kg', 'Cherry per kg'],
    ...t.yields.map((y) => [
      y.grade_name ?? 'Not by grade',
      y.cherry_kg,
      y.parchment_kg,
      y.cherry_per_parchment_kg,
    ]),
  );
  const c = t.changes;
  section(
    'Records changed',
    ['Reversed deliveries', String(c.reversed_deliveries), c.reversed_kg],
    ['Refused late deliveries', String(c.refused_late_deliveries)],
    ['Late deliveries waiting', String(c.late_deliveries_waiting)],
    ['Corrected weighings', String(c.corrected_weighings), c.corrected_kg],
    ['Farmer pickups short', String(c.pickup_losses), c.pickup_lost_kg],
    ['Loads short', String(c.load_losses)],
    ['Stock counts off', String(c.count_differences)],
  );
  section(
    'Corrected weighings',
    ['Corrected', 'Slip', 'Station', 'Before kg', 'After kg', 'Reason'],
    ...t.corrections.map((x) => [
      x.corrected_at,
      x.slip_number,
      x.station,
      x.before_kg ?? '',
      x.after_kg ?? '',
      x.reason,
    ]),
  );
  section(
    'Loads that arrived short',
    ['Sent on', 'Slip', 'From', 'To', 'Sent kg', 'Received kg', 'Lost kg', 'Decision'],
    ...t.losses.map((x) => [
      x.dispatched_at,
      x.slip_number,
      x.from_site,
      x.to_site,
      x.sent_kg,
      x.received_kg,
      x.lost_kg,
      statusLabel(x.status),
    ]),
  );
  section(
    'Stock counts off',
    ['Counted', 'Station', 'Form', 'Grade', 'Books kg', 'Counted kg', 'Difference kg', 'Decision'],
    ...t.count_differences.map((x) => [
      x.counted_at,
      x.station,
      formLabel(x.coffee_form),
      x.grade_name ?? '',
      x.book_kg,
      x.counted_kg,
      x.diff_kg,
      statusLabel(x.status),
    ]),
  );
  return rows;
}
