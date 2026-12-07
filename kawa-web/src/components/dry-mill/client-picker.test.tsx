import { fireEvent, render, screen } from '@testing-library/react';
import { useState } from 'react';
import { describe, expect, it } from 'vitest';

import { NO_CLIENT } from '@/lib/milling-client';

import { ClientPicker } from './client-picker';

const clients = [{ id: '1', name: 'Dukunde', contact: '0788000000', work_address: 'Huye' }];

function Harness() {
  const [entry, setEntry] = useState(NO_CLIENT);
  return <ClientPicker clients={clients} value={entry} onChange={setEntry} />;
}

const box = () => screen.getByRole('combobox', { name: 'Client' }) as HTMLInputElement;
const field = (name: string) => screen.getByLabelText(name) as HTMLInputElement;
const press = (name: string) => fireEvent.click(screen.getByRole('button', { name }));

describe('ClientPicker', () => {
  it('searches stored clients and fills in the chosen one’s address', () => {
    render(<Harness />);
    fireEvent.click(box());
    fireEvent.click(screen.getByRole('option', { name: /Dukunde/ }));
    expect(field('Work address (optional)').value).toBe('Huye');
    expect(screen.getByText('Contact: 0788000000')).toBeTruthy();
  });

  it('takes a new client in a dialog and selects them', () => {
    render(<Harness />);
    press('New client');
    fireEvent.change(field('Name'), { target: { value: ' Abahuje ' } });
    press('Add client');
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(box().value).toBe('Abahuje');
  });

  it('keeps the dialog open for a name already stored', () => {
    render(<Harness />);
    press('New client');
    fireEvent.change(field('Name'), { target: { value: 'dukunde' } });
    press('Add client');
    expect(screen.getByRole('dialog').textContent).toContain('already stored');
  });
});
