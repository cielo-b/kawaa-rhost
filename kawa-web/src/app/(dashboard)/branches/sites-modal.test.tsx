import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { api } from '@/lib/api';
import type { Facility } from '@/lib/models';
import { NO_BRANCH } from '@/lib/site-form';

import { SitesModal } from './sites-modal';

const site = (id: string, name: string) =>
  ({ id, name, code: id, type: 'collection_site', status: 'active' }) as Facility;

const press = (name: string) => fireEvent.click(screen.getByRole('button', { name }));

function open() {
  const onChanged = vi.fn();
  const patch = vi.spyOn(api, 'patch').mockResolvedValue({});
  render(
    <SitesModal
      title="Sites of Mushubati"
      places={[site('s1', 'Kinigi')]}
      canManage
      feeding={{ branchId: 'b1', existing: [{ site: site('s2', 'Nyange'), from: '' }], onChanged }}
      onClose={() => {}}
    />,
  );
  return { patch, onChanged };
}

describe('SitesModal', () => {
  afterEach(() => vi.restoreAllMocks());

  it('removes a site from the station only after it is confirmed', async () => {
    const { patch, onChanged } = open();
    fireEvent.click(screen.getByRole('button', { name: /Remove\s*Kinigi/ }));
    expect(patch).not.toHaveBeenCalled();
    press('Yes, remove');
    await waitFor(() => expect(onChanged).toHaveBeenCalled());
    expect(patch).toHaveBeenCalledWith('/facilities/s1', { branch_id: NO_BRANCH });
  });

  it('adds an existing site to the station', async () => {
    const { patch, onChanged } = open();
    fireEvent.change(screen.getByRole('combobox', { name: 'Existing site' }), {
      target: { value: 's2' },
    });
    press('Add to station');
    await waitFor(() => expect(onChanged).toHaveBeenCalled());
    expect(patch).toHaveBeenCalledWith('/facilities/s2', { branch_id: 'b1' });
  });
});
