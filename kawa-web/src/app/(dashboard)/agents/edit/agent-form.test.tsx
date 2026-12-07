import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { api } from '@/lib/api';
import type { Agent, Facility } from '@/lib/models';
import { AgentForm } from './agent-form';

const push = vi.fn();
let permissions: string[] = [];

vi.mock('next/navigation', () => ({ useRouter: () => ({ push }) }));
vi.mock('@/lib/session', () => ({
  useSession: () => ({
    can: (code: string) => permissions.includes(code),
    canOrgWide: (code: string) => permissions.includes(code),
  }),
}));

const facility = (id: string, name: string, type: string) =>
  ({ id, name, code: id, type, status: 'active' }) as Facility;

const facilities = [
  facility('f1', 'Kinigi', 'collection_site'),
  facility('f2', 'Nyange', 'collection_site'),
  facility('w1', 'Mushubati', 'washing_station'),
];

const assignment = (id: string, facility_id: string) => ({ id, facility_id, ended_at: null });

const agent = {
  id: 'a1',
  member_id: 'm1',
  agent_code: 'A0001',
  full_name: 'Eric Nsengimana',
  phone: '+250788123456',
  email: null,
  employment_type: 'employee',
  commission_per_kg: '20.00',
  payout_method: 'cash',
  payout_account: null,
  notes: null,
  status: 'active',
  assignments: [assignment('s1', 'f1')],
  delivery_stations: [],
} as unknown as Agent;

const withSites = (...ids: string[]) =>
  ({ ...agent, assignments: ids.map((f) => assignment(`s-${f}`, f)) }) as Agent;

const tick = (name: RegExp) => fireEvent.click(screen.getByRole('checkbox', { name }));
const save = () => fireEvent.click(screen.getByRole('button', { name: 'Save changes' }));

describe('editing a field agent', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    push.mockReset();
  });

  it('moves them to another site, adding the new one before ending the old', async () => {
    permissions = ['member.manage'];
    const patch = vi.spyOn(api, 'patch').mockResolvedValue(agent);
    const post = vi
      .spyOn(api, 'post')
      .mockResolvedValueOnce({
        ...agent,
        assignments: [assignment('s1', 'f1'), assignment('s2', 'f2')],
      })
      .mockResolvedValueOnce(withSites('f2'));
    const put = vi.spyOn(api, 'put').mockResolvedValue(agent);
    render(<AgentForm agent={agent} facilities={facilities} />);

    tick(/Nyange/);
    tick(/Kinigi/);
    save();

    await waitFor(() => expect(push).toHaveBeenCalledWith('/agents'));
    expect(post.mock.calls.map((c) => c[0])).toEqual([
      '/agents/a1/assignments',
      '/agents/a1/assignments/s1/end',
    ]);
    // The person and the stations were left alone, so neither is sent.
    expect(patch.mock.calls.map((c) => c[0])).toEqual(['/agents/a1']);
    expect(put).not.toHaveBeenCalled();
  });

  it('sends a changed name and chosen stations', async () => {
    permissions = ['member.manage'];
    const patch = vi.spyOn(api, 'patch').mockResolvedValue(agent);
    const put = vi.spyOn(api, 'put').mockResolvedValue(agent);
    render(<AgentForm agent={agent} facilities={facilities} />);

    fireEvent.change(screen.getByLabelText(/Full name/), { target: { value: 'Eric N.' } });
    tick(/Mushubati/);
    save();

    await waitFor(() => expect(push).toHaveBeenCalled());
    expect(patch.mock.calls[0]).toEqual(['/members/m1/details', { full_name: 'Eric N.' }]);
    expect(put.mock.calls[0]).toEqual(['/agents/a1/delivery-stations', { facility_ids: ['w1'] }]);
  });

  it('locks the person’s details without permission to manage users', () => {
    permissions = [];
    render(<AgentForm agent={agent} facilities={facilities} />);
    expect(screen.getByLabelText(/Full name/)).toHaveProperty('disabled', true);
    expect(screen.queryByRole('button', { name: 'Reset password' })).toBeNull();
  });

  it('will not leave an active agent with no site', async () => {
    permissions = [];
    const patch = vi.spyOn(api, 'patch');
    render(<AgentForm agent={agent} facilities={facilities} />);
    tick(/Kinigi/);
    save();
    expect(await screen.findByText('Choose at least one site.')).toBeTruthy();
    expect(patch).not.toHaveBeenCalled();
  });

  it('says what failed, and does not resend what was already saved', async () => {
    permissions = ['member.manage'];
    const patch = vi.spyOn(api, 'patch').mockResolvedValue(agent);
    vi.spyOn(api, 'post').mockRejectedValue(new Error('No connection.'));
    render(<AgentForm agent={agent} facilities={facilities} />);

    fireEvent.change(screen.getByLabelText(/Full name/), { target: { value: 'Eric N.' } });
    tick(/Nyange/);
    save();
    expect(await screen.findByText(/The sites could not be saved/)).toBeTruthy();
    expect(push).not.toHaveBeenCalled();

    patch.mockClear();
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Save changes' })).toHaveProperty(
        'disabled',
        false,
      ),
    );
    save();
    await waitFor(() => expect(patch).toHaveBeenCalled());
    expect(patch.mock.calls.map((c) => c[0])).toEqual(['/agents/a1']);
  });
});
