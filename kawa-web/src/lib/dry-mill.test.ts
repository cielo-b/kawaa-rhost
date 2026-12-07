import { describe, expect, it } from 'vitest';

import {
  grams,
  outturn,
  documentResult,
  millHoldings,
  overallOutturn,
  weighedLines,
} from './dry-mill';

describe('grams', () => {
  it('reads kilos exactly, and nothing else', () => {
    expect(grams('120.125')).toBe(120125);
    expect(grams('1.2345')).toBeNull();
    expect(grams('-3')).toBeNull();
  });
});

describe('outturn', () => {
  it('is green per hundred kilos of parchment', () => {
    expect(outturn(50, 40)).toBe('80.0%');
    expect(outturn(0, 0)).toBeNull();
  });
});

describe('millHoldings', () => {
  it('splits parchment from green coffee and totals each exactly', () => {
    const h = millHoldings([
      { coffee_form: 'dry_parchment', kg: '0.100' },
      { coffee_form: 'dry_parchment', kg: '0.200' },
      { coffee_form: 'green', kg: '40.000' },
    ]);
    expect([h.parchmentKg, h.greenKg, h.other.length]).toEqual([0.3, 40, 0]);
  });
});

describe('how a record turned out', () => {
  const doc = (kind: string, input_kg: string, output_kg: string) => ({
    kind,
    input_kg,
    output_kg,
  });

  it('says what a receipt was short, and a milling gave out', () => {
    expect(documentResult(doc('receipt', '100.000', '98.000'))).toEqual({
      text: '2 kg short',
      short: true,
    });
    expect(documentResult(doc('receipt', '10', '10')).text).toBe('All arrived');
    expect(documentResult(doc('milling', '50', '40')).text).toBe('Out-turn 80.0%');
  });

  it('weighs the overall out-turn by what went in, leaving receipts out', () => {
    expect(
      overallOutturn([
        doc('milling', '100', '80'),
        doc('milling', '300', '210'),
        doc('receipt', '9', '1'),
      ]),
    ).toBe('72.5%');
    expect(overallOutturn([])).toBeNull();
  });
});

describe('weighedLines', () => {
  it('weighs each category on its own line, leaving the empty ones out', () => {
    const got = weighedLines(['a', 'b', 'c'], {
      a: { kg: '200', sacks: '4' },
      b: { kg: '100', sacks: '' },
      c: { kg: '', sacks: '' },
    });
    expect(got).toEqual({
      lines: [
        { key: 'a', kg: '200', sacks: 4 },
        { key: 'b', kg: '100', sacks: 0 },
      ],
      totalKg: 300,
      problem: '',
    });
  });

  it('wants something weighed, and weighed properly', () => {
    expect(weighedLines(['a'], {}).problem).toMatch(/at least one/);
    expect(weighedLines(['a'], { a: { kg: 'x', sacks: '' } }).problem).toMatch(/Check/);
  });
});
