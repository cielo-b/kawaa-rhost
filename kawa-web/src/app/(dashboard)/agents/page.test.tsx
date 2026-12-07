import { fireEvent, render, screen, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { api } from '@/lib/api';
import AgentsPage from './page';

vi.mock('@/components/guards', () => ({
  Guard: ({ children }: { children: React.ReactNode }) => children,
}));
vi.mock('@/lib/session', () => ({
  useSession: () => ({ can: () => true, canAny: () => true }),
}));
vi.mock('@/components/top-agents-card', () => ({
  AGENT_MONEY_PERMISSIONS: [],
  TopAgentsCard: () => <p>ranking</p>,
}));

const assignment = (id: string, facility_name: string, ended_at: string | null) => ({
  id,
  facility_id: id,
  facility_name,
  started_at: '2026-01-05T00:00:00Z',
  ended_at,
});

const agent = {
  id: 'a1',
  agent_code: 'A0001',
  full_name: 'Eric Nsengimana',
  phone: '+250788123456',
  email: 'eric@example.com',
  employment_type: 'employee',
  commission_per_kg: '20.00',
  payout_method: 'bank',
  payout_account: '000-123',
  status: 'active',
  notes: 'Speaks French',
  assignments: [assignment('s1', 'Kinigi', null)],
  delivery_stations: [{ facility_id: 'w1', facility_name: 'Mushubati' }],
  created_at: '2026-01-05T00:00:00Z',
  updated_at: '2026-02-05T00:00:00Z',
};

beforeEach(() => {
  vi.spyOn(api, 'all').mockImplementation(async (path: string) =>
    path === '/agents' ? ([agent] as never) : ([] as never),
  );
  vi.spyOn(api, 'get').mockResolvedValue({
    ...agent,
    assignments: [...agent.assignments, assignment('s2', 'Nyange', '2026-01-01T00:00:00Z')],
  } as never);
});

describe('field agents list', () => {
  it('lists the agents in a table', async () => {
    render(<AgentsPage />);
    const table = await screen.findByRole('table', { name: 'Field agents' });
    expect(within(table).getByRole('rowheader', { name: 'Eric Nsengimana' })).toBeTruthy();
    expect(within(table).getByText('Kinigi')).toBeTruthy();
  });

  it('shows everything about an agent in a dialog, with past sites', async () => {
    render(<AgentsPage />);
    fireEvent.click(await screen.findByRole('button', { name: /^View ?Eric Nsengimana$/ }));
    const dialog = screen.getByRole('dialog', { name: 'Agent Eric Nsengimana' });
    expect(await within(dialog).findByText('Nyange')).toBeTruthy();
    for (const text of ['eric@example.com', 'Bank', '000-123', 'Mushubati', 'Speaks French']) {
      expect(within(dialog).getByText(text)).toBeTruthy();
    }
    fireEvent.click(within(dialog).getByRole('button', { name: 'Close' }));
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('shows the top agents only when asked', async () => {
    render(<AgentsPage />);
    const show = await screen.findByRole('button', { name: 'Show top agents' });
    expect(screen.queryByText('ranking')).toBeNull();
    fireEvent.click(show);
    expect(screen.getByText('ranking')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Hide top agents' }));
    expect(screen.queryByText('ranking')).toBeNull();
  });
});
