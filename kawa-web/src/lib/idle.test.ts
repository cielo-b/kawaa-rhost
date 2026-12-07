import { describe, expect, it } from 'vitest';

import { idleState } from './idle';

const MIN = 60_000;

describe('idleState', () => {
  it('is off when there is no timeout', () => {
    expect(idleState(10 * MIN, 0, 0)).toEqual({ kind: 'off' });
  });

  it('is active while there is plenty of time', () => {
    expect(idleState(5 * MIN, 0, 30)).toEqual({ kind: 'active' });
  });

  it('warns in the last minute, with the seconds left', () => {
    expect(idleState(29 * MIN + 15_000, 0, 30)).toEqual({ kind: 'warning', secondsLeft: 45 });
  });

  it('expires at the timeout', () => {
    expect(idleState(30 * MIN, 0, 30)).toEqual({ kind: 'expired' });
    expect(idleState(31 * MIN, 0, 30)).toEqual({ kind: 'expired' });
  });

  it('counts from the last activity', () => {
    expect(idleState(40 * MIN, 20 * MIN, 30)).toEqual({ kind: 'active' });
  });
});
