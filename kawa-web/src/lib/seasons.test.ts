import { describe, expect, it } from 'vitest';

import type { Session, SessionSite, SessionStatus } from './models';
import type { Permissions } from './nav';
import {
  blockingSites,
  currentSeason,
  suggestSeason,
  seasonActions,
  seasonDates,
  seasonLabel,
  seasonTone,
  siteActions,
  siteTone,
} from './seasons';

/**
 * These describe a user by the permissions they hold, as `nav.test.ts` does,
 * because that is all the lifecycle reads. The site argument matters here: the
 * API scopes session.close and session.reopen per site, so a manager of one
 * site must not be offered buttons on another.
 */
function userWith(permissions: string[], atSites: Record<string, string[]> = {}): Permissions {
  const held = new Set(permissions);
  const can = (code: string, facilityId?: string | null) => {
    if (!held.has(code)) return false;
    if (!facilityId) return true;
    const scoped = atSites[code];
    // No scope recorded means the grant covers every site.
    return scoped === undefined || scoped.includes(facilityId);
  };
  return {
    can,
    canAny: (...codes: string[]) => codes.some((c) => can(c)),
    canOrgWide: (c: string) => can(c),
    adminLevel: null,
    inAdminMode: false,
  };
}

function site(facilityId: string, status: SessionSite['status']): SessionSite {
  return {
    facility_id: facilityId,
    facility_code: facilityId.toUpperCase(),
    facility_name: `Site ${facilityId}`,
    status,
    opened_at: status === 'pending' ? null : '2026-03-01T06:00:00Z',
    closed_at: status === 'closed' ? '2026-07-31T18:00:00Z' : null,
  };
}

function season(
  status: SessionStatus,
  sites: SessionSite[] = [],
  extra: Partial<Session> = {},
): Session {
  return {
    id: 'season-1',
    code: '2026-A',
    name: 'Season A',
    currency: 'RWF',
    starts_on: '2026-03-01',
    ends_on: '2026-07-31',
    status,
    notes: null,
    reopen_count: 0,
    opened_at: null,
    closing_started_at: null,
    closed_at: null,
    created_at: '2026-02-01T00:00:00Z',
    updated_at: '2026-02-01T00:00:00Z',
    sites,
    ...extra,
  };
}

/** Everything a cooperative administrator holds for a season. */
const ADMIN = ['session.create', 'session.open', 'session.close', 'session.reopen'];

describe('seasonActions', () => {
  it('offers only opening a draft season', () => {
    const can = seasonActions(season('draft'), userWith(ADMIN));
    expect(can.open).toBe(true);
    expect(can.edit).toBe(true);
    expect(can.addSite).toBe(true);
    expect(can.price).toBe(true);
    // The API accepts start-closing from open only, and close from closing.
    expect(can.startClosing).toBe(false);
    expect(can.close).toBe(false);
    expect(can.reopen).toBe(false);
  });

  it('offers winding an open season down, not closing it outright', () => {
    const can = seasonActions(season('open'), userWith(ADMIN));
    expect(can.startClosing).toBe(true);
    expect(can.close).toBe(false);
    expect(can.open).toBe(false);
    expect(can.edit).toBe(true);
  });

  it('offers closing only once the season is closing', () => {
    const can = seasonActions(season('closing_pending'), userWith(ADMIN));
    expect(can.close).toBe(true);
    expect(can.reopen).toBe(true);
    // A season being closed is no longer editable, and takes no new prices.
    expect(can.edit).toBe(false);
    expect(can.price).toBe(false);
  });

  it('offers only reopening a closed season', () => {
    const can = seasonActions(season('closed'), userWith(ADMIN));
    expect(can.reopen).toBe(true);
    expect(can.close).toBe(false);
    expect(can.startClosing).toBe(false);
    expect(can.edit).toBe(false);
  });

  it('offers nothing after the second payment is settled', () => {
    const can = seasonActions(season('second_payment_settled'), userWith(ADMIN));
    expect(Object.values(can).every((v) => v === false)).toBe(true);
  });

  it('offers nothing to a user without the permission, whatever the status', () => {
    const can = seasonActions(season('draft'), userWith(['pricing.view']));
    expect(can.open).toBe(false);
    expect(can.edit).toBe(false);
    // Pricing a draft season is the season's own state, not a permission: the
    // pricing screens check pricing.create themselves.
    expect(can.price).toBe(true);
  });
});

describe('siteActions', () => {
  const sites = [site('a', 'open'), site('b', 'closed'), site('c', 'pending')];

  it('offers closing an open site and reopening a closed one', () => {
    const s = season('open', sites);
    const user = userWith(['session.close', 'session.reopen']);
    expect(siteActions(s, sites[0]!, user)).toEqual({ close: true, reopen: false });
    expect(siteActions(s, sites[1]!, user)).toEqual({ close: false, reopen: true });
    // A site that has not opened yet is neither closed nor open.
    expect(siteActions(s, sites[2]!, user)).toEqual({ close: false, reopen: false });
  });

  it('respects the site a permission was granted at', () => {
    const s = season('open', sites);
    // A manager of site b alone: they may reopen b and must not touch a.
    const manager = userWith(['session.close', 'session.reopen'], {
      'session.close': ['b'],
      'session.reopen': ['b'],
    });
    expect(siteActions(s, sites[0]!, manager).close).toBe(false);
    expect(siteActions(s, sites[1]!, manager).reopen).toBe(true);
  });

  it('offers nothing once the season itself is closed', () => {
    // The API answers "Reopen the season first", so the site button would fail.
    const s = season('closed', sites);
    const user = userWith(['session.close', 'session.reopen']);
    expect(siteActions(s, sites[1]!, user).reopen).toBe(false);
  });

  it('still allows closing a site while the season is closing', () => {
    const s = season('closing_pending', sites);
    const user = userWith(['session.close']);
    expect(siteActions(s, sites[0]!, user).close).toBe(true);
  });
});

describe('blockingSites', () => {
  it('names the sites that stop the season closing', () => {
    const s = season('closing_pending', [
      site('a', 'open'),
      site('b', 'closed'),
      site('c', 'open'),
    ]);
    expect(blockingSites(s).map((x) => x.facility_id)).toEqual(['a', 'c']);
  });

  it('is empty once every site is closed', () => {
    const s = season('closing_pending', [site('a', 'closed'), site('b', 'closed')]);
    expect(blockingSites(s)).toEqual([]);
  });

  it('does not count a site that never opened', () => {
    const s = season('closing_pending', [site('a', 'pending')]);
    expect(blockingSites(s)).toEqual([]);
  });
});

describe('currentSeason', () => {
  it('prefers the season coffee is being bought in', () => {
    const seasons = [season('closed'), season('draft'), season('open')];
    expect(currentSeason(seasons)?.status).toBe('open');
  });

  it('falls back through closing, then draft', () => {
    expect(
      currentSeason([season('closed'), season('draft'), season('closing_pending')])?.status,
    ).toBe('closing_pending');
    expect(currentSeason([season('closed'), season('draft')])?.status).toBe('draft');
  });

  it('shows the newest when nothing is running', () => {
    // The API orders by start date descending, so the first is the newest.
    const seasons = [
      season('archived', [], { id: 'newest' }),
      season('closed', [], { id: 'older' }),
    ];
    expect(currentSeason(seasons)?.id).toBe('newest');
  });

  it('answers null when there are none', () => {
    expect(currentSeason([])).toBeNull();
  });
});

describe('presentation', () => {
  it('reads a season as its code and name, without repeating one', () => {
    expect(seasonLabel(season('open'))).toBe('2026-A · Season A');
    const unnamed = season('open', [], { name: '2026-A' });
    expect(seasonLabel(unnamed)).toBe('2026-A');
  });

  it('shows the dates as the API sent them, with no timezone applied', () => {
    // A season starting on the first of March started then everywhere; putting
    // a plain date through a timezone can move it a day.
    expect(seasonDates(season('open'))).toBe('2026-03-01 → 2026-07-31');
  });

  it('tones an open season as good and a draft as needing attention', () => {
    expect(seasonTone('open')).toBe('ok');
    expect(seasonTone('draft')).toBe('warn');
    expect(seasonTone('closing_pending')).toBe('warn');
    expect(seasonTone('closed')).toBe('info');
    expect(siteTone('open')).toBe('ok');
    expect(siteTone('pending')).toBe('warn');
    expect(siteTone('closed')).toBe('info');
  });
});

describe('suggestSeason', () => {
  /** A season carrying only the code, which is all the suggestion reads. */
  const coded = (code: string) => season('closed', [], { code });

  it('codes a season by its crop year and a letter', () => {
    // Rwanda's main harvest runs roughly March to July, so that is the window
    // offered — a starting point, not a rule. The year pair is the season's own
    // start year and the next, as the cooperatives write it.
    const s = suggestSeason([], new Date('2026-01-15T00:00:00Z'));
    expect(s).toEqual({
      code: '2026/2027-A',
      name: '2026/2027 Season A',
      starts_on: '2026-03-01',
      ends_on: '2026-07-31',
    });
  });

  it('moves to the next letter once one is taken', () => {
    const s = suggestSeason([coded('2026/2027-A')], new Date('2026-08-10T00:00:00Z'));
    expect(s.code).toBe('2026/2027-B');
    expect(s.starts_on).toBe('2026-09-01');
    expect(s.ends_on).toBe('2026-12-31');
  });

  it('counts a letter as taken whichever way the code was written', () => {
    // An earlier season coded plainly still holds its letter, so the next
    // suggestion does not collide with it.
    const s = suggestSeason([coded('2026-A')], new Date('2026-08-10T00:00:00Z'));
    expect(s.code).toBe('2026/2027-B');
  });

  it('never suggests a season that has already finished', () => {
    // Both of this year's windows have closed, so the suggestion is next year
    // — and the crop year moves with it.
    const s = suggestSeason([], new Date('2026-12-31T00:00:00Z'));
    expect(s.code).toBe('2027/2028-A');
    expect(s.starts_on).toBe('2027-03-01');
  });

  it('never suggests starting in the past', () => {
    // Mid-harvest, the window has opened: buying cannot have begun already, so
    // the start is today rather than the first of March.
    const s = suggestSeason([], new Date('2026-05-20T00:00:00Z'));
    expect(s.code).toBe('2026/2027-A');
    expect(s.starts_on).toBe('2026-05-20');
    expect(s.ends_on).toBe('2026-07-31');
  });

  it('keeps going past the two conventional windows', () => {
    const s = suggestSeason(
      [coded('2026/2027-A'), coded('2026/2027-B')],
      new Date('2026-06-01T00:00:00Z'),
    );
    expect(s.code).toBe('2026/2027-C');
    // Past the two windows it offers today to the year's end rather than
    // inventing a third convention.
    expect(s.starts_on).toBe('2026-06-01');
    expect(s.ends_on).toBe('2026-12-31');
  });

  it('ignores codes from other crop years and other shapes', () => {
    const s = suggestSeason(
      [coded('2025/2026-A'), coded('2026/A'), coded('2026/2028-A'), coded('HARVEST-1')],
      new Date('2026-01-01T00:00:00Z'),
    );
    expect(s.code).toBe('2026/2027-A');
  });

  it('reads a code whatever its case and padding', () => {
    const s = suggestSeason([coded(' 2026/2027-a ')], new Date('2026-01-01T00:00:00Z'));
    expect(s.code).toBe('2026/2027-B');
  });

  it('names the season the same way it codes it', () => {
    const s = suggestSeason([], new Date('2026-01-01T00:00:00Z'));
    expect(s.code.startsWith('2026/2027')).toBe(true);
    expect(s.name.startsWith('2026/2027')).toBe(true);
  });

  it('stays inside the 32 characters the API allows for a code', () => {
    const s = suggestSeason([], new Date('2026-01-01T00:00:00Z'));
    expect(s.code.length).toBeLessThanOrEqual(32);
  });

  it('always suggests a real date pair, start before end', () => {
    for (const day of ['2026-01-01', '2026-04-15', '2026-08-01', '2026-12-30']) {
      const s = suggestSeason([], new Date(`${day}T00:00:00Z`));
      expect(s.starts_on <= s.ends_on).toBe(true);
      expect(s.starts_on).toMatch(/^\d{4}-\d{2}-\d{2}$/);
      expect(s.ends_on).toMatch(/^\d{4}-\d{2}-\d{2}$/);
    }
  });
});
