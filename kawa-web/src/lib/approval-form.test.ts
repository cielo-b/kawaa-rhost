import { describe, expect, it } from 'vitest';

import { blankRow, payloadFrom, rowsFromBands, rowsProblem, type RuleRow } from './approval-form';
import type { ApprovalBand } from './models';

const row = (over: Partial<RuleRow> = {}): RuleRow => ({ ...blankRow('0'), ...over });

describe('rowsFromBands', () => {
  it('starts with one rule from 0 when nothing is set', () => {
    expect(rowsFromBands([])).toEqual([blankRow('0')]);
  });
  it('reads a band with people as chosen, and one without as anyone', () => {
    const bands: ApprovalBand[] = [
      { kind: 'expense', min_amount: '0.00', required: 1, require_all: false, approvers: [] },
      {
        kind: 'expense',
        min_amount: '50000.00',
        required: 2,
        require_all: false,
        approvers: [
          { id: 'a', name: 'Ann' },
          { id: 'b', name: 'Ben' },
        ],
      },
    ];
    expect(rowsFromBands(bands)).toEqual([
      row(),
      row({ min: '50000', who: 'chosen', count: 2, people: ['a', 'b'] }),
    ]);
  });
});

describe('rowsProblem', () => {
  it('accepts a sensible ladder', () => {
    expect(rowsProblem([row(), row({ min: '50000', count: 2 })])).toBeNull();
    expect(rowsProblem([])).toBeNull();
  });
  it('wants the first rule to start at 0 and the rest in order', () => {
    expect(rowsProblem([row({ min: '1000' })])).toMatch(/start at 0/);
    expect(rowsProblem([row(), row({ min: '5000' }), row({ min: '1000' })])).toMatch(/in order/);
    expect(rowsProblem([row(), row({ min: '0' })])).toMatch(/same amount/);
    expect(rowsProblem([row(), row({ min: 'lots' })])).toMatch(/Rule 2/);
  });
  it('wants people chosen, and no more approvals than people', () => {
    expect(rowsProblem([row({ who: 'chosen' })])).toMatch(/choose who/);
    expect(rowsProblem([row({ who: 'chosen', count: 3, people: ['a', 'b'] })])).toMatch(
      /3 approvals/,
    );
    expect(rowsProblem([row({ who: 'chosen', count: 2, people: ['a', 'b'] })])).toBeNull();
    expect(rowsProblem([row({ who: 'chosen', all: true, people: ['a', 'b', 'c'] })])).toBeNull();
  });
});

describe('payloadFrom', () => {
  it('sends anyone as a count with no list', () => {
    expect(payloadFrom([row({ count: 2 })])).toEqual([
      { min_amount: '0', required: 2, require_all: false, approver_ids: [] },
    ]);
  });
  it('sends all of the list as require_all', () => {
    expect(payloadFrom([row({ who: 'chosen', all: true, count: 2, people: ['a', 'b'] })])).toEqual([
      { min_amount: '0', required: 1, require_all: true, approver_ids: ['a', 'b'] },
    ]);
  });
  it('drops a chosen list that was left behind when the rule went back to anyone', () => {
    expect(payloadFrom([row({ who: 'anyone', all: true, people: ['a'] })])[0]).toMatchObject({
      require_all: false,
      approver_ids: [],
    });
  });
});
