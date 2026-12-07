import { describe, expect, it } from 'vitest';

import { choicesFor, heldTotal, holding, mostToApply, sameBuyer } from './advances';
import type { BuyerAdvance } from './models';

const advance = (p: Partial<BuyerAdvance>) =>
  ({
    id: 'a',
    buyer: 'Buyer Ltd',
    status: 'open',
    balance: '100000.00',
    currency: 'RWF',
    received_at: '2026-11-10T08:00:00Z',
    ...p,
  }) as BuyerAdvance;

describe('holding', () => {
  it('keeps what still holds money, oldest first so the oldest money is used first', () => {
    const list = holding([
      advance({ id: 'new', received_at: '2026-11-20T08:00:00Z' }),
      advance({ id: 'used', status: 'used', balance: '0.00' }),
      advance({ id: 'gone', status: 'cancelled', balance: '0.00' }),
      advance({ id: 'old', received_at: '2026-11-01T08:00:00Z' }),
    ]);
    expect(list.map((a) => a.id)).toEqual(['old', 'new']);
  });
});

describe('sameBuyer', () => {
  it('ignores capitals and accents, and accepts one name inside the other', () => {
    expect(sameBuyer('Rwanda Coffee Traders Ltd', 'rwanda coffee traders')).toBe(true);
    expect(sameBuyer('Café Kivu', 'cafe kivu ltd')).toBe(true);
    expect(sameBuyer('Musanze Hub', 'Kigali Roasters')).toBe(false);
  });

  it('never matches an empty name', () => {
    expect(sameBuyer('', 'Buyer')).toBe(false);
    expect(sameBuyer('Buyer', '  ')).toBe(false);
  });
});

describe('choicesFor', () => {
  it('offers the sale’s buyer first and keeps everybody else’s apart', () => {
    const c = choicesFor(
      [
        advance({ id: 'mine', buyer: 'Buyer Ltd' }),
        advance({ id: 'other', buyer: 'Somebody Else' }),
      ],
      'buyer ltd',
    );
    expect(c.theirs.map((a) => a.id)).toEqual(['mine']);
    expect(c.others.map((a) => a.id)).toEqual(['other']);
  });
});

describe('mostToApply', () => {
  it('is what the sale owes, or less when the advance holds less', () => {
    expect(mostToApply('106000.00', advance({ balance: '250000.00' }))).toBe('106000.00');
    expect(mostToApply('106000.00', advance({ balance: '40000.00' }))).toBe('40000.00');
    expect(mostToApply('106000.00', undefined)).toBe('106000.00');
  });
});

describe('heldTotal', () => {
  it('adds only what is still held, in cents', () => {
    expect(
      heldTotal([
        advance({ balance: '100000.50' }),
        advance({ balance: '25.25' }),
        advance({ status: 'used', balance: '0.00' }),
        advance({ status: 'cancelled', balance: '0.00' }),
      ]),
    ).toBe(10002575);
  });
});
