import { describe, expect, it } from 'vitest';

import type { LabourOwed } from './models';
import { payEach } from './pay-workers';

const workers = ['a', 'b', 'c'].map((id) => ({ worker_id: id }) as LabourOwed);
const reason = () => 'refused';

describe('payEach', () => {
  it('pays each in turn and carries on past a failure', async () => {
    const out = await payEach(
      workers,
      async (w) => {
        if (w.worker_id === 'b') throw new Error('no');
      },
      { reason },
    );
    expect(out.paid.map((w) => w.worker_id)).toEqual(['a', 'c']);
    expect(out.failed.map((f) => f.worker.worker_id)).toEqual(['b']);
  });

  it('pays nobody further once told to stop', async () => {
    let done = 0;
    const out = await payEach(workers, async () => {}, {
      reason,
      stop: () => done === 1,
      progress: (n) => {
        done = n;
      },
    });
    expect(out.paid).toHaveLength(1);
  });
});
