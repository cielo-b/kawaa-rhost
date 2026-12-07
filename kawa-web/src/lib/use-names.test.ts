import { describe, expect, it } from 'vitest';

import { nameResolvers } from './use-names';
import type { PriceBoard } from './models';

function board(sites: { id: string; code: string; name: string }[]): PriceBoard {
  return {
    session_id: 'season-1',
    currency: 'RWF',
    at: '2026-03-15T09:00:00Z',
    sites: sites.map((s) => ({
      facility_id: s.id,
      facility_code: s.code,
      facility_name: s.name,
      site_status: 'open',
    })),
    grades: [
      { id: 'g1', code: 'G', name: 'Gold', coffee_form: 'cherry' },
      { id: 'g2', code: 'S', name: 'Silver', coffee_form: 'cherry' },
    ],
    prices: [],
    pending_count: 0,
    missing_prices: 0,
  };
}

/**
 * The screens that list prices only get a site's code from the API, so this is
 * what turns "RWINYANA" back into the name the user typed.
 */
describe('nameResolver', () => {
  it('answers with the name the user gave the site', () => {
    const { siteName } = nameResolvers(board([{ id: 's1', code: 'RWINYANA', name: 'Rwinyana' }]));
    expect(siteName('s1', 'RWINYANA')).toBe('Rwinyana');
  });

  it('falls back to the code for a site it does not know', () => {
    // Better a code than a blank: a price has to say where it applies, and a
    // site closed out of the season is still on an old proposal.
    const { siteName } = nameResolvers(board([{ id: 's1', code: 'A', name: 'Site A' }]));
    expect(siteName('gone', 'OLDSITE')).toBe('OLDSITE');
  });

  it('falls back to the code before the board has loaded', () => {
    expect(nameResolvers(null).siteName('s1', 'RWINYANA')).toBe('RWINYANA');
    expect(nameResolvers(null).gradeName('g1', 'G')).toBe('G');
  });

  it('keeps each site distinct', () => {
    const { siteName } = nameResolvers(
      board([
        { id: 's1', code: 'A', name: 'Rwinyana' },
        { id: 's2', code: 'B', name: 'Kinigi' },
      ]),
    );
    expect(siteName('s1', 'A')).toBe('Rwinyana');
    expect(siteName('s2', 'B')).toBe('Kinigi');
  });

  it('prefers a real name even when it matches no code pattern', () => {
    const { siteName } = nameResolvers(board([{ id: 's1', code: 'S1', name: '  Rwinyana  ' }]));
    // Whatever the API sends is what the user typed; this does not reformat it.
    expect(siteName('s1', 'S1')).toBe('  Rwinyana  ');
  });
});

describe('nameResolvers, grades', () => {
  it("answers with the grade's real name, not its label", () => {
    // "G" is a label an agent reads on a phone; "Gold" is what the grade is.
    const { gradeName } = nameResolvers(board([{ id: 's1', code: 'A', name: 'Site A' }]));
    expect(gradeName('g1', 'G')).toBe('Gold');
    expect(gradeName('g2', 'S')).toBe('Silver');
  });

  it('falls back to the code for a grade it does not know', () => {
    const { gradeName } = nameResolvers(board([{ id: 's1', code: 'A', name: 'Site A' }]));
    expect(gradeName('retired', 'OLD')).toBe('OLD');
  });

  it('keeps sites and grades apart, though both are keyed by id', () => {
    const { siteName, gradeName } = nameResolvers(
      board([{ id: 'g1', code: 'A', name: 'A site that shares an id' }]),
    );
    expect(siteName('g1', 'A')).toBe('A site that shares an id');
    expect(gradeName('g1', 'G')).toBe('Gold');
  });
});
