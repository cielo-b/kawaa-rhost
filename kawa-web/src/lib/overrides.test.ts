import { describe, expect, it } from 'vitest';

import {
  choiceFor,
  choicesOf,
  effective,
  sameChoices,
  toOverrides,
  verbCounts,
  verbOf,
} from './overrides';

describe('toOverrides', () => {
  it('leaves inherit out and sorts the rest', () => {
    expect(toOverrides({ b: 'deny', a: 'allow', c: 'inherit' })).toEqual([
      { permission_code: 'a', effect: 'allow' },
      { permission_code: 'b', effect: 'deny' },
    ]);
  });

  it('round-trips with choicesOf', () => {
    const overrides = [{ permission_code: 'a', effect: 'deny' as const }];
    expect(toOverrides(choicesOf(overrides))).toEqual(overrides);
  });
});

describe('effective', () => {
  it('lets deny win over a role and allow win over its absence', () => {
    expect(effective('deny', true)).toBe(false);
    expect(effective('allow', false)).toBe(true);
    expect(effective('inherit', true)).toBe(true);
    expect(effective('inherit', false)).toBe(false);
  });
});

describe('sameChoices', () => {
  it('treats an explicit inherit as no override', () => {
    expect(sameChoices({ a: 'inherit' }, {})).toBe(true);
    expect(sameChoices({ a: 'allow' }, {})).toBe(false);
  });
});

describe('choiceFor', () => {
  it('needs an override only where the wish differs from the roles', () => {
    expect(choiceFor(true, true)).toBe('inherit');
    expect(choiceFor(false, false)).toBe('inherit');
    expect(choiceFor(true, false)).toBe('allow');
    expect(choiceFor(false, true)).toBe('deny');
  });
});

describe('verbs', () => {
  it('takes the action from the end of the code', () => {
    expect(verbOf('payment.approve')).toBe('approve');
    expect(verbOf('stock.out.approve')).toBe('approve');
    expect(verbOf('read')).toBe('read');
  });

  it('counts the actions, commonest first', () => {
    expect(verbCounts(['a.read', 'b.read', 'a.manage', 'c.approve'])).toEqual([
      { verb: 'read', count: 2 },
      { verb: 'approve', count: 1 },
      { verb: 'manage', count: 1 },
    ]);
  });
});
