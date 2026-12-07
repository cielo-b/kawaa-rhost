import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import type { AgentMoney } from '@/lib/models';
import { FloatForm } from './float-form';

const agent = (sites: AgentMoney['sites']) =>
  ({
    agent_id: 'a1',
    full_name: 'Marie Claire',
    session_id: 's1',
    currency: 'RWF',
    float_in_hand: '120000.00',
    sites,
  }) as AgentMoney;

const site = (id: string, name: string) => ({ facility_id: id, facility_name: name });

describe('FloatForm', () => {
  it('takes the site from the agent’s own position, so it needs no permission to read agents', () => {
    render(
      <FloatForm
        agent={agent([site('f1', 'Kinigi')])}
        kind="issued"
        onClose={vi.fn()}
        onSaved={vi.fn()}
      />,
    );
    expect(screen.getByText('For Kinigi.')).toBeTruthy();
    const save = screen.getByRole('button', { name: /record/i }) as HTMLButtonElement;
    expect(save.disabled).toBe(false);
  });

  it('lets the cash be given for any of several sites', () => {
    render(
      <FloatForm
        agent={agent([site('f1', 'Kinigi'), site('f2', 'Mushubati')])}
        kind="issued"
        onClose={vi.fn()}
        onSaved={vi.fn()}
      />,
    );
    const options = screen.getAllByRole('option').map((o) => o.textContent);
    expect(options).toContain('Kinigi');
    expect(options).toContain('Mushubati');
  });

  it('says so, and will not save, when the agent works at no site', () => {
    render(<FloatForm agent={agent([])} kind="issued" onClose={vi.fn()} onSaved={vi.fn()} />);
    expect(screen.getByText(/no current site/i)).toBeTruthy();
    expect((screen.getByRole('button', { name: /record/i }) as HTMLButtonElement).disabled).toBe(
      true,
    );
  });

  it('says how much the agent is holding when taking cash back', () => {
    render(
      <FloatForm
        agent={agent([site('f1', 'Kinigi')])}
        kind="returned"
        onClose={vi.fn()}
        onSaved={vi.fn()}
      />,
    );
    expect(screen.getByText(/They are holding/)).toBeTruthy();
    expect(screen.getByText(/120,000/)).toBeTruthy();
  });
});
