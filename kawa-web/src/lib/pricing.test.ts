import { describe, expect, it } from 'vitest';

import type { BoardCell, PaymentTerms, Price, PriceBoard } from './models';
import {
  approvalTone,
  approvesOnSave,
  groupHistory,
  indexBoard,
  missingCells,
  priceableGrades,
  splitPending,
  unpricedGrades,
} from './pricing';

function cell(
  facilityId: string,
  gradeId: string,
  price: string,
  terms: PaymentTerms = 'paid_now',
  extra: Partial<BoardCell> = {},
): BoardCell {
  return {
    facility_id: facilityId,
    grade_id: gradeId,
    payment_terms: terms,
    price_id: `${facilityId}-${gradeId}-${terms}`,
    price_per_kg: price,
    version: 1,
    effective_from: '2026-03-01T06:00:00Z',
    deferred_due_days: terms === 'deferred' ? 30 : null,
    below_reference: false,
    ...extra,
  };
}

function board(
  sites: { id: string; status?: string }[],
  grades: string[],
  prices: BoardCell[],
  extra: Partial<PriceBoard> = {},
): PriceBoard {
  return {
    session_id: 'season-1',
    currency: 'RWF',
    at: '2026-03-15T09:00:00Z',
    sites: sites.map((s) => ({
      facility_id: s.id,
      facility_code: s.id.toUpperCase(),
      facility_name: `Site ${s.id}`,
      site_status: s.status ?? 'open',
    })),
    grades: grades.map((g) => ({
      id: g,
      code: g.toUpperCase(),
      name: `Grade ${g.toUpperCase()}`,
      // A grade id prefixed "green-" is a dry-mill grade, which lets a test
      // mix the stages without a second fixture.
      coffee_form: g.startsWith('green') ? ('green' as const) : ('cherry' as const),
    })),
    prices,
    pending_count: 0,
    missing_prices: 0,
    ...extra,
  };
}

describe('indexBoard', () => {
  it('finds the price in force for a site, grade and payment terms', () => {
    const b = board(
      [{ id: 's1' }, { id: 's2' }],
      ['a', 'b'],
      [cell('s1', 'a', '600.00'), cell('s1', 'a', '650.00', 'deferred'), cell('s2', 'b', '500.00')],
    );
    const index = indexBoard(b);
    expect(index.at('s1', 'a')?.price_per_kg).toBe('600.00');
    expect(index.at('s1', 'a', 'deferred')?.price_per_kg).toBe('650.00');
    expect(index.at('s2', 'b')?.price_per_kg).toBe('500.00');
  });

  it('answers null where no price has been approved, never a default', () => {
    // This is the rule the API enforces as `no_approved_price`: an unpriced
    // grade blocks the delivery rather than being sold at a fallback.
    const index = indexBoard(board([{ id: 's1' }], ['a', 'b'], [cell('s1', 'a', '600.00')]));
    expect(index.at('s1', 'b')).toBeNull();
    expect(index.at('nowhere', 'a')).toBeNull();
    // A paid-now price is not a deferred one.
    expect(index.at('s1', 'a', 'deferred')).toBeNull();
  });

  it('defaults to the paid-now price, which is what most deliveries use', () => {
    const index = indexBoard(board([{ id: 's1' }], ['a'], [cell('s1', 'a', '600.00')]));
    expect(index.at('s1', 'a')).toEqual(index.at('s1', 'a', 'paid_now'));
  });

  it('says whether the season uses deferred prices at all', () => {
    expect(indexBoard(board([{ id: 's1' }], ['a'], [cell('s1', 'a', '600')])).hasDeferred).toBe(
      false,
    );
    expect(
      indexBoard(board([{ id: 's1' }], ['a'], [cell('s1', 'a', '650', 'deferred')])).hasDeferred,
    ).toBe(true);
  });
});

describe('missingCells', () => {
  it("carries the grade's real name, which is what a warning says", () => {
    // A warning reading "G missing at RWINYANA" tells a user less than
    // "Gold missing at Rwinyana".
    const b = board([{ id: 's1' }], ['a'], []);
    expect(missingCells(b)[0]).toMatchObject({
      facilityName: 'Site s1',
      gradeCode: 'A',
      gradeName: 'Grade A',
    });
  });

  it('names every open site and grade with no paid-now price', () => {
    const b = board(
      [{ id: 's1' }, { id: 's2' }],
      ['a', 'b'],
      [cell('s1', 'a', '600.00'), cell('s2', 'a', '610.00')],
    );
    expect(missingCells(b).map((g) => `${g.facilityId}/${g.gradeCode}`)).toEqual(['s1/B', 's2/B']);
  });

  it('agrees with the count the API sends while every grade is priceable', () => {
    const b = board([{ id: 's1' }, { id: 's2' }], ['a', 'b'], [cell('s1', 'a', '600.00')], {
      missing_prices: 3,
    });
    expect(missingCells(b)).toHaveLength(b.missing_prices);
  });

  it('ignores a site that is not buying, where a gap blocks nothing', () => {
    const b = board(
      [
        { id: 's1', status: 'closed' },
        { id: 's2', status: 'pending' },
      ],
      ['a'],
      [],
    );
    expect(missingCells(b)).toEqual([]);
  });

  it('does not count a deferred price as filling the paid-now gap', () => {
    // An agent paying cash needs a paid-now price; the deferred one is a
    // different offer, so the gap is real.
    const b = board([{ id: 's1' }], ['a'], [cell('s1', 'a', '650', 'deferred')]);
    expect(missingCells(b)).toHaveLength(1);
  });

  it('is empty when every open site prices every grade', () => {
    const b = board([{ id: 's1' }], ['a', 'b'], [cell('s1', 'a', '600'), cell('s1', 'b', '500')]);
    expect(missingCells(b)).toEqual([]);
  });
});

function price(
  id: string,
  facility: string,
  grade: string,
  version: number,
  extra: Partial<Price> = {},
): Price {
  return {
    id,
    session_id: 'season-1',
    facility_id: facility,
    facility_code: facility.toUpperCase(),
    grade_id: grade,
    grade_code: grade.toUpperCase(),
    coffee_form: 'cherry',
    payment_terms: 'paid_now',
    version,
    currency: 'RWF',
    price_per_kg: '600.00',
    deferred_due_days: null,
    effective_from: '2026-03-01T06:00:00Z',
    reference_price_per_kg: null,
    below_reference: false,
    status: 'approved',
    notes: null,
    created_by: 'user-1',
    created_at: '2026-03-01T05:00:00Z',
    decided_by: null,
    decided_at: null,
    decision_reason: null,
    approvals: 0,
    ...extra,
  };
}

describe('groupHistory', () => {
  it('groups every version of one site, grade and terms together, newest first', () => {
    const series = groupHistory([
      price('p1', 's1', 'a', 1),
      price('p3', 's1', 'a', 3),
      price('p2', 's1', 'a', 2),
    ]);
    expect(series).toHaveLength(1);
    expect(series[0]!.versions.map((v) => v.version)).toEqual([3, 2, 1]);
  });

  it('keeps paid-now and deferred apart: they are different prices', () => {
    const series = groupHistory([
      price('p1', 's1', 'a', 1),
      price('p2', 's1', 'a', 1, { payment_terms: 'deferred', deferred_due_days: 30 }),
    ]);
    expect(series).toHaveLength(2);
  });

  it('orders by site then grade, so the list reads like the board', () => {
    const series = groupHistory([
      price('p1', 's2', 'b', 1),
      price('p2', 's1', 'b', 1),
      price('p3', 's1', 'a', 1),
    ]);
    expect(series.map((s) => `${s.facilityCode}/${s.gradeCode}`)).toEqual(['S1/A', 'S1/B', 'S2/B']);
  });

  it('does not mutate what it was given', () => {
    const input = [price('p1', 's1', 'a', 1), price('p2', 's1', 'a', 2)];
    const order = input.map((p) => p.id);
    groupHistory(input);
    expect(input.map((p) => p.id)).toEqual(order);
  });

  it('answers with nothing for nothing', () => {
    expect(groupHistory([])).toEqual([]);
  });
});

describe('splitPending', () => {
  const pending = { status: 'pending_approval' as const };

  it('keeps a user away from approving their own proposal', () => {
    // Four-eyes: the API refuses it, so offering the button would be a lie.
    const prices = [
      price('mine', 's1', 'a', 1, { ...pending, created_by: 'me' }),
      price('theirs', 's1', 'b', 1, { ...pending, created_by: 'someone-else' }),
    ];
    const split = splitPending(prices, 'me');
    expect(split.own.map((p) => p.id)).toEqual(['mine']);
    expect(split.toDecide.map((p) => p.id)).toEqual(['theirs']);
  });

  it('leaves out anything already decided', () => {
    const prices = [
      price('approved', 's1', 'a', 1, { status: 'approved', created_by: 'them' }),
      price('rejected', 's1', 'b', 1, { status: 'rejected', created_by: 'them' }),
      price('waiting', 's1', 'c', 1, { ...pending, created_by: 'them' }),
    ];
    const split = splitPending(prices, 'me');
    expect(split.toDecide.map((p) => p.id)).toEqual(['waiting']);
    expect(split.own).toEqual([]);
  });

  it('treats everything as someone else’s when the caller is unknown', () => {
    // created_by is nullable, so a signed-out or unresolved user must not match
    // a proposal whose author the API did not record.
    const prices = [price('p1', 's1', 'a', 1, { ...pending, created_by: null })];
    expect(splitPending(prices, 'me').toDecide).toHaveLength(1);
    expect(splitPending(prices, null).own).toHaveLength(1);
  });
});

describe('approvalTone', () => {
  it('tones each status so the pill matches what happened', () => {
    expect(approvalTone('approved')).toBe('ok');
    expect(approvalTone('pending_approval')).toBe('warn');
    expect(approvalTone('rejected')).toBe('danger');
    expect(approvalTone('withdrawn')).toBe('info');
  });
});

describe('priceableGrades', () => {
  it("keeps the grades a season buys and drops the dry mill's", () => {
    // A season's sites are collection sites and green coffee is hulled at the
    // mill, so a green grade is not something a season prices.
    const b = board([{ id: 's1' }], ['a', 'green-aa'], []);
    expect(priceableGrades(b).map((g) => g.id)).toEqual(['a']);
    expect(unpricedGrades(b).map((g) => g.id)).toEqual(['green-aa']);
  });

  it('leaves parchment out: the washing station makes it from cherry, so nobody sells it at a site', () => {
    const b = board([{ id: 's1' }], ['a'], []);
    const withParchment: typeof b = {
      ...b,
      grades: [
        { id: 'p', code: 'P', name: 'Parchment A', coffee_form: 'wet_parchment' },
        { id: 'd', code: 'D', name: 'Dry A', coffee_form: 'dry_parchment' },
      ],
    };
    expect(priceableGrades(withParchment)).toEqual([]);
    expect(unpricedGrades(withParchment).map((g) => g.id)).toEqual(['p', 'd']);
  });

  it('does not report a dry-mill grade as an unpriced gap', () => {
    // This is the false alarm the stage distinction exists to prevent: nobody
    // buys green coffee at a collection site, so its missing price blocks
    // nothing. The API's own missing_prices still counts it, which is why this
    // number can be the lower of the two.
    const b = board([{ id: 's1' }], ['a', 'green-aa'], [cell('s1', 'a', '600')], {
      missing_prices: 1,
    });
    expect(missingCells(b)).toEqual([]);
    expect(b.missing_prices).toBe(1);
  });

  it('still reports a real gap when the stages are mixed', () => {
    const b = board([{ id: 's1' }], ['a', 'b', 'green-aa'], [cell('s1', 'a', '600')]);
    expect(missingCells(b).map((g) => g.gradeCode)).toEqual(['B']);
  });
});

describe('approvesOnSave', () => {
  const needsApproval = { price_approvals_required: 1 };
  const doesNot = { price_approvals_required: 0 };

  it('is true only where the rule is off and the user could approve anyway', () => {
    expect(approvesOnSave(doesNot, true)).toBe(true);
  });

  it('is false while the organization requires two people', () => {
    expect(approvesOnSave(needsApproval, true)).toBe(false);
  });

  it('grants nobody a power they did not hold', () => {
    // The setting shortcuts the second pair of eyes; it is not a way to approve
    // without pricing.approve.
    expect(approvesOnSave(doesNot, false)).toBe(false);
    expect(approvesOnSave(needsApproval, false)).toBe(false);
  });

  it('is false in platform mode, where there is no organization', () => {
    expect(approvesOnSave(null, true)).toBe(false);
  });
});
