import { describe, expect, it } from 'vitest';

import { ratesFrom, ratesProblem, runActions, runTone, type RunUser } from './farmer-runs';
import type { FarmerPaymentRun } from './models';

const run = (p: Partial<FarmerPaymentRun>) =>
  ({ kind: 'owed', status: 'pending_approval', created_by_id: 'u-acc', ...p }) as FarmerPaymentRun;
const user = (p: Partial<RunUser>): RunUser => ({
  id: 'u-mgr',
  canCreate: false,
  canApproveOwed: false,
  canApproveSecond: false,
  canPay: false,
  ...p,
});

describe('runTone', () => {
  it('reads the status', () => {
    expect(runTone('paid')).toBe('ok');
    expect(runTone('pending_approval')).toBe('warn');
    expect(runTone('approved')).toBe('warn');
    expect(runTone('rejected')).toBe('danger');
    expect(runTone('cancelled')).toBe('info');
  });
});

describe('runActions', () => {
  it('lets somebody else approve a waiting run', () => {
    expect(runActions(run({}), user({ canApproveOwed: true })).approve).toBe(true);
  });

  it('never lets the person who drew it up approve it, and says why', () => {
    const a = runActions(run({}), user({ id: 'u-acc', canApproveOwed: true }));
    expect(a.approve).toBe(false);
    expect(a.reason).toMatch(/somebody else/);
  });

  it('asks for the second-payment permission to approve a second payment', () => {
    const second = run({ kind: 'second' });
    expect(runActions(second, user({ canApproveOwed: true })).approve).toBe(false);
    expect(runActions(second, user({ canApproveSecond: true })).approve).toBe(true);
  });

  it('pays only an approved run, and only for those who may pay', () => {
    expect(runActions(run({ status: 'approved' }), user({ canPay: true })).pay).toBe(true);
    expect(runActions(run({ status: 'approved' }), user({})).pay).toBe(false);
    expect(runActions(run({ status: 'pending_approval' }), user({ canPay: true })).pay).toBe(false);
  });

  it('cancels a run that has not been paid', () => {
    expect(runActions(run({}), user({ canCreate: true })).cancel).toBe(true);
    expect(runActions(run({ status: 'approved' }), user({ canCreate: true })).cancel).toBe(true);
    expect(runActions(run({ status: 'paid' }), user({ canCreate: true })).cancel).toBe(false);
    expect(runActions(run({ status: 'rejected' }), user({ canCreate: true })).cancel).toBe(false);
  });
});

describe('rates', () => {
  it('keeps only the grades that were given a rate', () => {
    expect(ratesFrom({ a: '50', b: '', c: ' 40 ' })).toEqual([
      { grade_id: 'a', rate_per_kg: '50' },
      { grade_id: 'c', rate_per_kg: '40' },
    ]);
  });

  it('asks for at least one rate and refuses nonsense', () => {
    expect(ratesProblem({ a: '' })).toMatch(/at least one/);
    expect(ratesProblem({ a: '0' })).toMatch(/more than zero/);
    expect(ratesProblem({ a: 'abc' })).toMatch(/more than zero/);
    expect(ratesProblem({ a: '50', b: '' })).toBeNull();
  });
});
