import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import type { BuyerAdvance, StockReceivable } from '@/lib/models';
import { PaymentForm, receivedAt } from './payment-form';

const sale = {
  id: 's1',
  buyer: 'Rwanda Coffee Traders',
  currency: 'RWF',
  outstanding: '106000.00',
} as StockReceivable;

const advance = (p: Partial<BuyerAdvance>) =>
  ({
    id: 'a1',
    buyer: 'Rwanda Coffee Traders',
    status: 'open',
    balance: '250000.00',
    currency: 'RWF',
    received_at: '2026-11-10T08:00:00Z',
    ...p,
  }) as BuyerAdvance;

const show = (advances: BuyerAdvance[] = []) =>
  render(
    <PaymentForm
      sale={sale}
      advances={advances}
      money={(v) => v}
      onClose={vi.fn()}
      onRecorded={vi.fn()}
      onFailure={vi.fn()}
    />,
  );

describe('receivedAt', () => {
  it('leaves today to the server, and sends an earlier day as midday so it is never in the future', () => {
    const today = new Date().toISOString().slice(0, 10);
    expect(receivedAt(today)).toBeUndefined();
    expect(receivedAt('')).toBeUndefined();
    expect(receivedAt('2020-01-02')).toBe('2020-01-02T12:00:00Z');
  });
});

describe('PaymentForm', () => {
  it('starts with what is still owed, since most buyers pay in full', () => {
    show();
    expect((screen.getByLabelText(/Amount/) as HTMLInputElement).value).toBe('106000');
  });

  it('asks when the money arrived, and will not take a future date', () => {
    show();
    const date = screen.getByLabelText('Date received') as HTMLInputElement;
    expect(date.max).toBe(new Date().toISOString().slice(0, 10));
  });

  it('offers only the ways money arrives when there is no advance to use', () => {
    show();
    const methods = (screen.getByLabelText('Paid by') as HTMLSelectElement).options;
    expect([...methods].map((o) => o.value)).toEqual([
      'cash',
      'mobile_money',
      'bank_transfer',
      'cheque',
    ]);
  });

  it('offers to use an advance when the buyer has paid one', () => {
    show([advance({})]);
    const methods = (screen.getByLabelText('Paid by') as HTMLSelectElement).options;
    expect([...methods].map((o) => o.value)).toContain('advance');
  });

  it('shows which advance to use, the buyer’s first, and says no money comes in', () => {
    show([advance({ id: 'mine' }), advance({ id: 'other', buyer: 'Somebody Else' })]);
    fireEvent.change(screen.getByLabelText('Paid by'), { target: { value: 'advance' } });
    expect(screen.getByLabelText('Which advance')).toBeTruthy();
    const groups = screen.getAllByRole('group').map((g) => g.getAttribute('label'));
    expect(groups).toEqual(['From Rwanda Coffee Traders', "Another buyer's advance"]);
    expect(screen.getByText(/No money comes in/)).toBeTruthy();
    // The date received and the reference are about money arriving, so they go.
    expect(screen.queryByLabelText('Date received')).toBeNull();
    expect(screen.getByRole('button', { name: 'Apply the advance' })).toBeTruthy();
  });

  it('says how much the chosen advance holds', () => {
    show([advance({ id: 'mine', balance: '40000.00' })]);
    fireEvent.change(screen.getByLabelText('Paid by'), { target: { value: 'advance' } });
    fireEvent.change(screen.getByLabelText('Which advance'), { target: { value: 'mine' } });
    expect(screen.getByText(/This advance holds/)).toBeTruthy();
  });
});
