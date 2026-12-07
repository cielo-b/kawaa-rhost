import { describe, expect, it } from 'vitest';

import { loanTotals, repaymentProblem } from './loans';
import type { Loan } from './models';

describe('repaymentProblem', () => {
  it('takes interest alone, and refuses more of the loan than is owed', () => {
    expect(repaymentProblem('', '500', '1000.00')).toBe('');
    expect(repaymentProblem('1000.01', '', '1000.00')).toMatch(/more of the loan/);
    expect(repaymentProblem('', '', '1000.00')).toMatch(/what was paid/);
  });
});

describe('loanTotals', () => {
  it('leaves out loans repaid or cancelled', () => {
    const loan = (status: string, outstanding: string) => ({ status, outstanding }) as Loan;
    expect(
      loanTotals([
        loan('open', '0.10'),
        loan('overdue', '0.20'),
        loan('cancelled', '9'),
        loan('repaid', '0'),
      ]),
    ).toEqual({ owed: 0.3, overdue: 0.2 });
  });
});
