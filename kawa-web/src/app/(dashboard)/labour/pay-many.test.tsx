import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import { PayMany } from './pay-many';

const workers = ['Alice', 'Bosco', 'Claude'].map((name) => ({
  worker_id: name,
  full_name: name,
  days: 1,
  oldest_date: '2026-12-01',
  amount: '1000.00',
}));

const box = (name: RegExp) => screen.getByRole('checkbox', { name }) as HTMLInputElement;

describe('PayMany', () => {
  it('ticks everybody at once and lets somebody be left out', () => {
    render(<PayMany workers={workers} onClose={vi.fn()} onDone={vi.fn()} />);
    fireEvent.click(box(/Select all 3/));
    expect(screen.getByRole('status').textContent).toContain('3 workers selected');
    fireEvent.click(box(/Bosco/));
    expect(screen.getByRole('status').textContent).toContain('2 workers selected');
    expect(box(/Select all 3/).indeterminate).toBe(true);
  });

  it('keeps those already ticked while searching', () => {
    render(<PayMany workers={workers} onClose={vi.fn()} onDone={vi.fn()} />);
    fireEvent.click(box(/Alice/));
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'bos' } });
    fireEvent.click(box(/Select all 1 found/));
    expect(screen.getByRole('status').textContent).toContain('2 workers selected');
  });
});
