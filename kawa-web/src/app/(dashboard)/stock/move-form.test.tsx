import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { api } from '@/lib/api';
import type { Grade } from '@/lib/models';
import { MoveForm } from './move-form';

vi.mock('@/lib/api', () => ({
  api: { items: vi.fn(), post: vi.fn() },
}));

const grades = [
  { id: 'g1', name: 'A1', status: 'active', coffee_form: 'dry_parchment' },
] as Grade[];

function setup(mode: 'out' | 'in') {
  render(
    <MoveForm
      mode={mode}
      facilityId="f1"
      destinations={[]}
      grades={grades}
      carriers={[]}
      onClose={vi.fn()}
      onDone={vi.fn()}
    />,
  );
}

/** Opens the searchable "Sold to" box once the buyers have loaded, and picks an option from it. */
async function pickBuyer(name: string | RegExp) {
  await waitFor(() => expect(vi.mocked(api.items)).toHaveBeenCalled());
  const box = screen.getByRole('combobox', { name: 'Sold to' });
  await waitFor(() => {
    fireEvent.click(box);
    expect(screen.getByRole('option', { name })).toBeTruthy();
  });
  fireEvent.click(screen.getByRole('option', { name }));
}

describe('MoveForm', () => {
  beforeEach(() => {
    vi.mocked(api.items).mockResolvedValue([
      { name: 'Sucafina', contact: '0788000001' },
      { name: 'Rwacof', contact: null },
    ]);
    vi.mocked(api.post).mockResolvedValue({});
  });

  it('offers the buyers already sold to, and a way to type one that is not listed', async () => {
    setup('out');
    fireEvent.click(screen.getByRole('button', { name: /sale to a buyer/i }));
    await waitFor(() => {
      fireEvent.click(screen.getByRole('combobox', { name: 'Sold to' }));
      expect(screen.getByRole('option', { name: /Sucafina/ })).toBeTruthy();
    });
    expect(screen.getByRole('option', { name: /not listed/i })).toBeTruthy();
  });

  it('sends a listed buyer by name', async () => {
    setup('out');
    fireEvent.click(screen.getByRole('button', { name: /sale to a buyer/i }));
    await pickBuyer('Rwacof');
    fireEvent.change(screen.getByLabelText('Grade, line 1'), { target: { value: 'g1' } });
    fireEvent.change(screen.getByLabelText('Kilos, line 1'), { target: { value: '100' } });
    fireEvent.click(screen.getByRole('button', { name: /record the sale/i }));
    await waitFor(() => expect(api.post).toHaveBeenCalled());
    expect(vi.mocked(api.post).mock.calls[0]?.[1]).toMatchObject({
      purpose: 'sale',
      buyer: 'Rwacof',
    });
  });

  it('sends the contact of a buyer who is not listed', async () => {
    setup('out');
    fireEvent.click(screen.getByRole('button', { name: /sale to a buyer/i }));
    await pickBuyer(/not listed/i);
    fireEvent.change(screen.getByLabelText("Buyer's name"), { target: { value: 'New Buyer' } });
    fireEvent.change(screen.getByLabelText(/phone or email/i), { target: { value: '0788123456' } });
    fireEvent.change(screen.getByLabelText('Grade, line 1'), { target: { value: 'g1' } });
    fireEvent.change(screen.getByLabelText('Kilos, line 1'), { target: { value: '100' } });
    fireEvent.click(screen.getByRole('button', { name: /record the sale/i }));
    await waitFor(() => expect(api.post).toHaveBeenCalled());
    expect(vi.mocked(api.post).mock.calls[0]?.[1]).toMatchObject({
      buyer: 'New Buyer',
      buyer_contact: '0788123456',
    });
  });

  it('takes in coffee from a chosen origin, or one typed', async () => {
    setup('in');
    fireEvent.change(screen.getByLabelText('Where it came from'), { target: { value: '__other' } });
    fireEvent.change(screen.getByLabelText(/^where from/i), {
      target: { value: 'Neighbour farm' },
    });
    fireEvent.change(screen.getByLabelText('Kilos, line 1'), { target: { value: '50' } });
    fireEvent.click(screen.getByRole('button', { name: /take in/i }));
    await waitFor(() => expect(api.post).toHaveBeenCalled());
    expect(vi.mocked(api.post).mock.calls[0]?.[1]).toMatchObject({ note: 'Neighbour farm' });
  });

  it('will not take coffee in without saying where it came from', async () => {
    setup('in');
    fireEvent.change(screen.getByLabelText('Kilos, line 1'), { target: { value: '50' } });
    fireEvent.click(screen.getByRole('button', { name: /take in/i }));
    await waitFor(() => expect(screen.getByText('Say where the coffee came from.')).toBeTruthy());
    expect(api.post).not.toHaveBeenCalled();
  });

  it('saves a buyer who is not listed, with no sale, and chooses them', async () => {
    vi.mocked(api.post).mockResolvedValue({ name: 'New Buyer', contact: '0788123456' });
    setup('out');
    fireEvent.click(screen.getByRole('button', { name: /sale to a buyer/i }));
    await pickBuyer(/not listed/i);
    fireEvent.change(screen.getByLabelText("Buyer's name"), { target: { value: 'New Buyer' } });
    fireEvent.change(screen.getByLabelText(/phone or email/i), { target: { value: '0788123456' } });
    fireEvent.click(screen.getByRole('button', { name: /save this buyer/i }));
    await waitFor(() => expect(api.post).toHaveBeenCalled());
    expect(vi.mocked(api.post).mock.calls[0]).toEqual([
      '/stock/buyers',
      { facility_id: 'f1', name: 'New Buyer', contact: '0788123456' },
    ]);
  });
});
