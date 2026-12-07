/** Paying several daily workers in one go. Each is still their own payment in the books. */
import type { LabourOwed } from './models';

export interface PayOutcome {
  paid: LabourOwed[];
  failed: { worker: LabourOwed; reason: string }[];
}

/**
 * Pays the workers one after another, carrying on past any that fail. `stop` is asked before each,
 * so that closing the dialog pays nobody further.
 */
export async function payEach(
  workers: LabourOwed[],
  pay: (worker: LabourOwed) => Promise<unknown>,
  {
    reason,
    stop = () => false,
    progress = () => {},
  }: {
    reason: (error: unknown) => string;
    stop?: () => boolean;
    progress?: (done: number) => void;
  },
): Promise<PayOutcome> {
  const out: PayOutcome = { paid: [], failed: [] };
  for (const worker of workers) {
    if (stop()) break;
    try {
      await pay(worker);
      out.paid.push(worker);
    } catch (e) {
      out.failed.push({ worker, reason: reason(e) });
    }
    progress(out.paid.length + out.failed.length);
  }
  return out;
}
