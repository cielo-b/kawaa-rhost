import { describe, expect, it } from 'vitest';

import {
  AMOUNT_PATTERN,
  amountString,
  compareAmounts,
  editableAmount,
  formatAmount,
  formatPerKg,
  formatPrice,
  isBelow,
  isZeroDecimal,
  parseAmount,
  parseSignedAmount,
  sameAmount,
  sharedAmount,
} from './money';

/**
 * These cases are the ones the backend's money package and the field app both
 * test, so the three agree on what a price is. A disagreement here is a farmer
 * paid the wrong amount, which is why the arithmetic is integer throughout.
 */
describe('parseSignedAmount', () => {
  it('accepts a derived amount that has gone negative, unlike a price', () => {
    expect(parseSignedAmount('-5000.00')).toBe(-500_000);
    expect(parseSignedAmount('5000')).toBe(500_000);
    expect(parseSignedAmount('nonsense')).toBeNull();
    // A price or a payment is never negative, so the plain parser still refuses one.
    expect(parseAmount('-1')).toBeNull();
  });
});

describe('parseAmount', () => {
  it('reads the forms the API sends', () => {
    expect(parseAmount('600')).toBe(60000);
    expect(parseAmount('600.5')).toBe(60050);
    expect(parseAmount('600.50')).toBe(60050);
    expect(parseAmount('0')).toBe(0);
    expect(parseAmount(' 600 ')).toBe(60000);
  });

  it('refuses anything that is not an amount, rather than guessing', () => {
    // A price the dashboard cannot read must not become a number: silently
    // reading "6OO" as 600 would send a wrong price to the server.
    expect(parseAmount('6OO')).toBeNull();
    expect(parseAmount('600.555')).toBeNull();
    expect(parseAmount('-600')).toBeNull();
    expect(parseAmount('')).toBeNull();
    expect(parseAmount('1e3')).toBeNull();
  });

  it('matches the pattern the forms validate with', () => {
    for (const good of ['600', '600.5', '600.50', '0.01']) {
      expect(AMOUNT_PATTERN.test(good)).toBe(true);
      expect(parseAmount(good)).not.toBeNull();
    }
    for (const bad of ['600.555', '-1', 'abc']) {
      expect(AMOUNT_PATTERN.test(bad)).toBe(false);
    }
  });
});

describe('amountString', () => {
  it('always writes two decimals, which is what the API reads', () => {
    expect(amountString(60000)).toBe('600.00');
    expect(amountString(60050)).toBe('600.50');
    expect(amountString(1)).toBe('0.01');
  });

  it('round-trips through parseAmount', () => {
    for (const value of ['600', '600.50', '0.01', '1234567.89']) {
      expect(amountString(parseAmount(value)!)).toBe(Number(value).toFixed(2));
    }
  });
});

describe('formatAmount', () => {
  it('drops the minor unit for a currency that has none', () => {
    // RWF has no minor unit, so a price of 600 francs is "600", never "600.00".
    expect(isZeroDecimal('RWF')).toBe(true);
    expect(formatAmount(60000, 'RWF')).toBe('600');
    expect(formatAmount(3600000, 'RWF')).toBe('36,000');
  });

  it('keeps it for a currency that has one', () => {
    expect(isZeroDecimal('USD')).toBe(false);
    expect(formatAmount(60050, 'USD')).toBe('600.50');
    expect(formatAmount(123456789, 'USD')).toBe('1,234,567.89');
  });

  it('reads the currency case-insensitively', () => {
    expect(isZeroDecimal('rwf')).toBe(true);
  });
});

describe('formatPrice', () => {
  it('shows one of the API price strings at the currency precision', () => {
    expect(formatPrice('600.00', 'RWF')).toBe('600');
    expect(formatPrice('600.50', 'USD')).toBe('600.50');
    expect(formatPerKg('600.00', 'RWF')).toBe('600 RWF/kg');
  });

  it('shows an unreadable value as it arrived rather than as zero', () => {
    // Inventing 0 for a price the dashboard cannot parse would be worse than
    // odd formatting: it reads as free coffee.
    expect(formatPrice('n/a', 'RWF')).toBe('n/a');
  });
});

describe('compareAmounts and isBelow', () => {
  it('compares without floating point', () => {
    expect(compareAmounts('600', '600.00')).toBe(0);
    expect(compareAmounts('599.99', '600')).toBeLessThan(0);
    expect(compareAmounts('600.01', '600')).toBeGreaterThan(0);
  });

  it('answers null when either side is not an amount', () => {
    expect(compareAmounts('x', '600')).toBeNull();
    expect(compareAmounts('600', '')).toBeNull();
  });

  it('calls a price below the floor only when it really is', () => {
    expect(isBelow('599', '600')).toBe(true);
    expect(isBelow('600', '600')).toBe(false);
    expect(isBelow('601', '600')).toBe(false);
    // An unreadable value is not treated as below: the API decides, and
    // flagging it here would warn about nothing.
    expect(isBelow('x', '600')).toBe(false);
  });
});

describe('editableAmount', () => {
  it('gives a value a text box can hold: no separators', () => {
    // formatAmount would group this as "36,000", which is not a number a
    // price input can be submitted with.
    expect(editableAmount('36000.00', 'RWF')).toBe('36000');
    expect(formatAmount(3600000, 'RWF')).toBe('36,000');
  });

  it('drops the minor unit only where the currency has none', () => {
    expect(editableAmount('600.00', 'RWF')).toBe('600');
    expect(editableAmount('600.00', 'USD')).toBe('600.00');
    expect(editableAmount('600.50', 'USD')).toBe('600.50');
  });

  it('hands back an unreadable value untouched', () => {
    expect(editableAmount('n/a', 'RWF')).toBe('n/a');
  });

  it('round-trips a price the user did not touch', () => {
    // The propose grid opens on these, so a price typed back unchanged must
    // not register as an edit.
    expect(sameAmount(editableAmount('600.00', 'RWF'), '600.00')).toBe(true);
  });
});

describe('sameAmount', () => {
  it('treats the ways of writing one price as one price', () => {
    expect(sameAmount('600', '600.00')).toBe(true);
    expect(sameAmount('600.5', '600.50')).toBe(true);
    expect(sameAmount(' 600 ', '600')).toBe(true);
  });

  it('separates prices that differ, however slightly', () => {
    expect(sameAmount('600', '600.01')).toBe(false);
    expect(sameAmount('600', '')).toBe(false);
  });

  it('compares unreadable values as text, so two of them are not "equal money"', () => {
    expect(sameAmount('n/a', 'n/a')).toBe(true);
    expect(sameAmount('n/a', 'x')).toBe(false);
  });
});

describe('sharedAmount', () => {
  it('is the value every row agrees on', () => {
    expect(sharedAmount(['600', '600', '600'])).toBe('600');
  });

  it('is blank once one row differs', () => {
    // The "all sites" box goes empty rather than claiming a value that is not
    // actually set everywhere.
    expect(sharedAmount(['600', '610', '600'])).toBe('');
  });

  it('counts the ways of writing one amount as agreement', () => {
    expect(sharedAmount(['600', '600.00', '600.0'])).toBe('600');
  });

  it('is blank for no rows, and for rows that are all empty', () => {
    expect(sharedAmount([])).toBe('');
    expect(sharedAmount(['', '', ''])).toBe('');
  });

  it('agrees on a single row', () => {
    expect(sharedAmount(['600'])).toBe('600');
  });

  it('compares unreadable values as text', () => {
    expect(sharedAmount(['n/a', 'n/a'])).toBe('n/a');
    expect(sharedAmount(['n/a', '600'])).toBe('');
  });
});
