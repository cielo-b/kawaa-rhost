/**
 * What may be done to a buying season, and to one site inside it.
 *
 * The API calls a season a *session*; this file keeps that name for the data
 * and uses "season" in anything a user reads, which is what the cooperatives
 * and the field app call it.
 *
 * The rules below mirror the transitions the API enforces
 * (`backend/internal/modules/sessions/sessions.go`) so a button is only offered
 * where the request would succeed. They are a courtesy, not a boundary: the
 * API decides, and a 409 is still shown if the two ever disagree.
 */
import type { Permissions } from './nav';
import type { Session, SessionSite, SessionStatus, SiteStatus } from './models';

/** The statuses a season passes through while coffee is being bought. */
const EDITABLE: SessionStatus[] = ['draft', 'open'];

/** One thing a user may do to a season now, as the screens offer it. */
export interface SeasonActions {
  /** Change the name, dates or notes: a draft or open season only. */
  edit: boolean;
  /** Add a collection site: a draft or open season only. */
  addSite: boolean;
  /** Open the season and its sites: from draft, and only from draft. */
  open: boolean;
  /** Move an open season to closing, which stops new deliveries. */
  startClosing: boolean;
  /** Close it for good, which needs every site closed first. */
  close: boolean;
  /** Reopen a closing or closed season; the API requires a reason. */
  reopen: boolean;
  /** Propose or approve prices: a draft or open season only. */
  price: boolean;
}

/**
 * The actions this user may take on this season: the API's own transition rules
 * narrowed by the permissions the user holds.
 *
 * `session.close` and `session.reopen` are site-scoped at the API, so a manager
 * may hold them at one site and not another. Here they are read org-wide,
 * because these four actions are the season's own rather than a site's; the
 * per-site pair below is what reads the scope.
 */
export function seasonActions(session: Session, user: Permissions): SeasonActions {
  const status = session.status;
  const editable = EDITABLE.includes(status);
  return {
    edit: editable && user.can('session.create'),
    addSite: editable && user.can('session.create'),
    open: status === 'draft' && user.can('session.open'),
    startClosing: status === 'open' && user.can('session.close'),
    close: status === 'closing_pending' && user.can('session.close'),
    reopen: (status === 'closing_pending' || status === 'closed') && user.can('session.reopen'),
    price: editable,
  };
}

/** What may be done to one site inside a season. */
export interface SiteActions {
  /** Close this site, which the API allows while the season is open or closing. */
  close: boolean;
  /** Reopen this closed site; the API requires a reason. */
  reopen: boolean;
}

/**
 * The actions this user may take on one site. Both permissions are checked at
 * that site, matching the API's `RequirePermission`, so a site manager sees
 * buttons only on the sites they run.
 */
export function siteActions(session: Session, site: SessionSite, user: Permissions): SiteActions {
  // Once the season itself is closed, a site is reopened by reopening the
  // season first — which is what the API answers with.
  const running = session.status === 'open' || session.status === 'closing_pending';
  return {
    close: running && site.status === 'open' && user.can('session.close', site.facility_id),
    reopen: running && site.status === 'closed' && user.can('session.reopen', site.facility_id),
  };
}

/**
 * Why closing the season is not offered yet. The API answers 409
 * `sites_still_open`, so saying it up front saves a pointless request — and
 * says which sites, which the error does not.
 */
export function blockingSites(session: Session): SessionSite[] {
  return session.sites.filter((s) => s.status === 'open');
}

/**
 * The season a screen should land on when the user has not picked one: the
 * season coffee is being bought in. Open first, then one closing, then the
 * newest draft, then whatever is newest — so a dashboard opened mid-harvest
 * shows the harvest, and one opened out of season shows what is being prepared.
 *
 * Several seasons can run at once (a cooperative may buy cherry and parchment
 * in parallel), so this is a default, never a claim that there is only one.
 */
export function currentSeason(seasons: Session[]): Session | null {
  const byPreference: SessionStatus[] = ['open', 'closing_pending', 'draft'];
  for (const status of byPreference) {
    const match = seasons.find((s) => s.status === status);
    if (match) return match;
  }
  return seasons[0] ?? null;
}

/** How a season reads in a picker: "2026/2027-A · Season A". */
export function seasonLabel(season: Session): string {
  return season.name === season.code ? season.code : `${season.code} · ${season.name}`;
}

/** The tone for a season's status pill. */
export function seasonTone(status: SessionStatus): 'ok' | 'warn' | 'info' {
  if (status === 'open') return 'ok';
  if (status === 'draft' || status === 'closing_pending') return 'warn';
  return 'info';
}

/** The tone for one site's status pill. */
export function siteTone(status: SiteStatus): 'ok' | 'warn' | 'info' {
  if (status === 'open') return 'ok';
  if (status === 'pending') return 'warn';
  return 'info';
}

/**
 * A season's dates as one line. The API sends plain dates (`2026-03-01`), so
 * they are shown as they came rather than put through a timezone: a season
 * starting on the first of March started then everywhere.
 */
export function seasonDates(season: Session): string {
  return `${season.starts_on} → ${season.ends_on}`;
}

/**
 * A starting point for a new season, so the form opens filled in rather than
 * blank.
 *
 * Rwanda's main harvest runs roughly March to July, and a smaller second
 * window follows later in the year, so seasons are conventionally coded by the
 * crop year they fall in and a letter: `2026/2027-A`, `2026/2027-B`. Those
 * windows are the defaults below. They are a suggestion and nothing more: the
 * user can change every field, and the form does not stop them.
 *
 * The year pair is the season's *start* year and the one after it, so a season
 * keeps the same code whenever it is created — pairing it with today's year
 * instead would name the same harvest differently either side of New Year.
 *
 * `today` is passed in rather than read from the clock so this can be tested.
 */
export interface SeasonSuggestion {
  code: string;
  name: string;
  starts_on: string;
  ends_on: string;
}

/** Month and day each conventional window opens and closes. */
const WINDOWS: Record<string, [string, string]> = {
  A: ['03-01', '07-31'],
  B: ['09-01', '12-31'],
};

const LETTERS = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ';

/**
 * The letters already used for a crop year, from codes shaped `2026/2027-A`.
 *
 * The plain `2026-A` form is accepted too: it is what this suggested before,
 * and a cooperative may well code seasons that way, so a letter already taken
 * must not be offered again just because the code is written differently.
 */
function usedLetters(existing: Session[], year: number): Set<string> {
  const used = new Set<string>();
  const shape = new RegExp(`^${year}(?:/${year + 1})?-([A-Z])$`);
  for (const season of existing) {
    const match = shape.exec(season.code.trim().toUpperCase());
    if (match?.[1]) used.add(match[1]);
  }
  return used;
}

/** The crop year a season starting in `year` belongs to: "2026/2027". */
function cropYear(year: number): string {
  return `${year}/${year + 1}`;
}

function iso(year: number, monthDay: string): string {
  return `${year}-${monthDay}`;
}

export function suggestSeason(existing: Session[], today: Date): SeasonSuggestion {
  const thisYear = today.getFullYear();
  const todayIso = today.toISOString().slice(0, 10);

  // Try this year first, then the next: a season whose window has already
  // closed is no use as a suggestion.
  for (const year of [thisYear, thisYear + 1]) {
    const used = usedLetters(existing, year);
    const letter = [...LETTERS].find((l) => !used.has(l));
    if (!letter) continue;

    const window = WINDOWS[letter];
    // Past the conventional windows, suggest the whole year rather than
    // inventing a third convention. It has to be *that* year, not today: a
    // code saying 2027/2028 beside a start date in 2026 is a contradiction.
    const startsOn = window ? iso(year, window[0]) : iso(year, '01-01');
    const endsOn = window ? iso(year, window[1]) : iso(year, '12-31');

    // A window that has already closed is not a suggestion worth making.
    if (endsOn < todayIso && year === thisYear) continue;

    return {
      code: `${cropYear(year)}-${letter}`,
      name: `${cropYear(year)} Season ${letter}`,
      // Never suggest starting in the past: buying cannot have begun already.
      starts_on: startsOn < todayIso ? todayIso : startsOn,
      ends_on: endsOn,
    };
  }

  // Unreachable in practice (26 seasons in a year), but the form still needs
  // something to open with.
  return {
    code: `${cropYear(thisYear + 1)}-A`,
    name: `${cropYear(thisYear + 1)} Season A`,
    starts_on: iso(thisYear + 1, WINDOWS['A']![0]),
    ends_on: iso(thisYear + 1, WINDOWS['A']![1]),
  };
}
