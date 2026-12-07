import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { api } from '@/lib/api';
import type { BuyerSummary } from '@/lib/models';
import { BuyerForm } from './buyer-form';

vi.mock('@/lib/api', () => ({ api: { post: vi.fn(), patch: vi.fn() } }));

const buyer = (p: Partial<BuyerSummary>) =>
  ({ id: 'b1', buyer: 'Kigali Traders', contact: '0788', sales: 0, ...p }) as BuyerSummary;

describe('BuyerForm', () => {
  beforeEach(() => {
    vi.mocked(api.post).mockResolvedValue({ id: 'b2', name: 'Huye Coffee', contact: null });
    vi.mocked(api.patch).mockResolvedValue({});
  });

  it('adds a buyer with no sale to them', async () => {
    const onSaved = vi.fn();
    render(<BuyerForm onClose={vi.fn()} onSaved={onSaved} />);
    fireEvent.change(screen.getByLabelText(/^name/i), { target: { value: 'Huye Coffee' } });
    fireEvent.click(screen.getByRole('button', { name: 'Add buyer' }));
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(vi.mocked(api.post).mock.calls[0]).toEqual(['/buyers', { name: 'Huye Coffee' }]);
  });

  it('will not add a buyer without a name', async () => {
    render(<BuyerForm onClose={vi.fn()} onSaved={vi.fn()} />);
    fireEvent.click(screen.getByRole('button', { name: 'Add buyer' }));
    await waitFor(() => expect(screen.getByText("Type the buyer's name.")).toBeTruthy());
    expect(api.post).not.toHaveBeenCalled();
  });

  it('lets a buyer nobody sold to be renamed', async () => {
    const onSaved = vi.fn();
    render(<BuyerForm buyer={buyer({})} onClose={vi.fn()} onSaved={onSaved} />);
    fireEvent.change(screen.getByLabelText(/^name/i), { target: { value: 'Kigali Traders Ltd' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(vi.mocked(api.patch).mock.calls[0]).toEqual([
      '/buyers/b1',
      { name: 'Kigali Traders Ltd', contact: '0788' },
    ]);
  });

  it('keeps the name of a buyer coffee was sold to and changes only the contact', async () => {
    const onSaved = vi.fn();
    render(<BuyerForm buyer={buyer({ sales: 3 })} onClose={vi.fn()} onSaved={onSaved} />);
    expect(screen.queryByLabelText(/^name/i)).toBeNull();
    fireEvent.change(screen.getByLabelText(/phone or email/i), {
      target: { value: 'new@buyer.rw' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(vi.mocked(api.patch).mock.calls[0]).toEqual(['/buyers/b1', { contact: 'new@buyer.rw' }]);
  });
});
