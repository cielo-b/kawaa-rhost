import { describe, expect, it } from 'vitest';

import { allowedGrams, editableKg, KG_PATTERN, kgText, PERCENT_PATTERN } from './weight-limit';

describe('the allowed weight difference', () => {
  const onePercent = { percent: '1', minKg: '', maxKg: '' };
  const bounded = { percent: '1', minKg: '0.5', maxKg: '10' };

  it('is the percentage alone when there are no kg limits', () => {
    expect(allowedGrams(onePercent, 80)).toBe(800);
    expect(allowedGrams(onePercent, 3000)).toBe(30_000);
  });

  it('is kept between the minimum and the maximum', () => {
    expect([20, 640, 3000].map((kg) => allowedGrams(bounded, kg))).toEqual([500, 6400, 10_000]);
  });

  it('is unknown while what is typed cannot be a limit', () => {
    expect(allowedGrams({ ...onePercent, percent: '51' }, 80)).toBeNull();
    expect(allowedGrams({ ...onePercent, percent: '' }, 80)).toBeNull();
    expect(allowedGrams({ ...onePercent, minKg: 'a' }, 80)).toBeNull();
    expect(allowedGrams({ percent: '1', minKg: '5', maxKg: '2' }, 80)).toBeNull();
  });

  it('accepts what the API accepts', () => {
    expect(['0', '1', '1.25', '49.99', '50'].every((v) => PERCENT_PATTERN.test(v))).toBe(true);
    expect(['50.01', '-1', '1.234', '100'].some((v) => PERCENT_PATTERN.test(v))).toBe(false);
    expect(KG_PATTERN.test('0.5') && !KG_PATTERN.test('-1') && !KG_PATTERN.test('1.2345')).toBe(
      true,
    );
  });

  it('reads well', () => {
    expect([kgText(500), kgText(6400), kgText(30_000)]).toEqual(['0.5 kg', '6.4 kg', '30 kg']);
    expect([editableKg('0.500'), editableKg('10.000'), editableKg(null)]).toEqual([
      '0.5',
      '10',
      '',
    ]);
  });
});
