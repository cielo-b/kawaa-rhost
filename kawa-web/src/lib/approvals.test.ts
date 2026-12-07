import { describe, expect, it } from 'vitest';

import {
  bandLine,
  bandsOf,
  callable,
  progressText,
  rangeText,
  sayOn,
  voteDone,
  whoText,
} from './approvals';
import type { ApprovalBand, ApprovalProgress } from './models';

const ann = { id: 'a', name: 'Ann' };
const ben = { id: 'b', name: 'Ben' };
const cy = { id: 'c', name: 'Cy' };

const band = (over: Partial<ApprovalBand> = {}): ApprovalBand => ({
  kind: 'expense',
  min_amount: '0.00',
  required: 1,
  require_all: false,
  approvers: [],
  ...over,
});

describe('whoText', () => {
  it('says one approver when nobody is named', () => {
    expect(whoText(band())).toBe('One approver, anyone who may approve');
    expect(whoText(band({ required: 2 }))).toBe('2 different approvers, anyone who may approve');
  });
  it('names the people on a list', () => {
    expect(whoText(band({ approvers: [ann, ben] }))).toBe('Any one of Ann, Ben');
    expect(whoText(band({ required: 2, approvers: [ann, ben, cy] }))).toBe('2 of Ann, Ben, Cy');
    expect(whoText(band({ require_all: true, approvers: [ann, ben] }))).toBe(
      'Everyone on the list: Ann, Ben',
    );
  });
});

describe('rangeText and bandLine', () => {
  it('covers any amount with a single rule', () => {
    expect(rangeText('0.00', null, 'RWF')).toBe('Any amount');
  });
  it('reads a ladder of bands', () => {
    const bands = [band(), band({ min_amount: '50000.00', required: 2 })];
    expect(bandLine(bands, 0, 'RWF')).toBe(
      'Up to 50,000 RWF: One approver, anyone who may approve',
    );
    expect(bandLine(bands, 1, 'RWF')).toBe(
      'From 50,000 RWF: 2 different approvers, anyone who may approve',
    );
    expect(rangeText('50000.00', '200000.00', 'RWF')).toBe('From 50,000 RWF up to 200,000 RWF');
  });
});

describe('bandsOf', () => {
  it('takes one kind, lowest first', () => {
    const all = [
      band({ kind: 'cash_out' }),
      band({ min_amount: '90000.00' }),
      band({ min_amount: '1000.00' }),
    ];
    expect(bandsOf(all, 'expense').map((b) => b.min_amount)).toEqual(['1000.00', '90000.00']);
  });
});

const progress = (over: Partial<ApprovalProgress> = {}): ApprovalProgress => ({
  needed: 2,
  have: 0,
  voters: [],
  allowed: [],
  approvers: [],
  ...over,
});

describe('progressText', () => {
  it('is silent when one approval is needed and nobody has given it', () => {
    expect(progressText(progress({ needed: 1 }))).toBeNull();
    expect(progressText(null)).toBeNull();
  });
  it('says how many have approved and who', () => {
    expect(progressText(progress())).toBe('0 of 2 approved');
    expect(progressText(progress({ have: 1, voters: [ann] }))).toBe('1 of 2 approved: Ann');
  });
});

describe('sayOn', () => {
  it('lets anyone decide when there is no list and they have not approved', () => {
    expect(sayOn(progress(), 'z')).toEqual({ approve: true, reject: true, why: null });
    expect(sayOn(null, 'z').approve).toBe(true);
  });
  it('lets somebody who approved reject but not approve again', () => {
    const s = sayOn(progress({ have: 1, voters: [ann] }), 'a');
    expect(s.approve).toBe(false);
    expect(s.reject).toBe(true);
    expect(s.why).toBe('You have approved this. It needs one more person.');
  });
  it('keeps somebody not on the list from either', () => {
    const s = sayOn(progress({ allowed: [ann, ben] }), 'z');
    expect(s).toEqual({ approve: false, reject: false, why: 'Only Ann, Ben may decide this.' });
    expect(sayOn(progress({ allowed: [ann, ben] }), 'b').approve).toBe(true);
  });
});

describe('voteDone', () => {
  it('says how many more are needed', () => {
    expect(voteDone(progress({ have: 1 }))).toBe(
      'Your approval is recorded. It needs one more person before it goes ahead.',
    );
    expect(voteDone(progress({ needed: 4, have: 1 }))).toMatch(/3 more people/);
    expect(voteDone(null)).toBe('Your approval is recorded.');
  });
});

describe('callable', () => {
  const a = { id: 'a', name: 'Ann', phone: null };
  const b = { id: 'b', name: 'Ben', phone: '+250788000001' };
  const c = { id: 'c', name: 'Cy', phone: '+250788000002' };

  it('leaves out the signed-in person and anyone skipped', () => {
    expect(callable([a, b, c], 'b', ['c']).map((p) => p.id)).toEqual(['a']);
  });

  it('puts people with a number first', () => {
    expect(callable([a, b], null).map((p) => p.id)).toEqual(['b', 'a']);
  });
});
