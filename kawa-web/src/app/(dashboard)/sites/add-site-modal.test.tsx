import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { api } from '@/lib/api';
import type { Facility } from '@/lib/models';

import { AddSiteModal } from './add-site-modal';

const kinigi = { id: 's1', name: 'Kinigi', type: 'collection_site', status: 'active' } as Facility;

describe('AddSiteModal', () => {
  afterEach(() => vi.restoreAllMocks());

  it('puts the ticked sites at the new washing station', async () => {
    const created = { id: 'w1', branch_id: 'b1' };
    vi.spyOn(api, 'post').mockResolvedValue(created);
    const patch = vi.spyOn(api, 'patch').mockResolvedValue({});
    const onSaved = vi.fn();
    render(
      <AddSiteModal kind="washing_station" sites={[kinigi]} onClose={() => {}} onSaved={onSaved} />,
    );
    fireEvent.change(screen.getByRole('textbox', { name: /^Name/ }), {
      target: { value: 'North' },
    });
    fireEvent.change(screen.getByRole('textbox', { name: /^Short code/ }), {
      target: { value: 'N1' },
    });
    fireEvent.click(screen.getByRole('checkbox', { name: /Kinigi/ }));
    fireEvent.click(screen.getByRole('button', { name: 'Add washing station' }));
    await waitFor(() => expect(onSaved).toHaveBeenCalledWith(created, []));
    expect(patch).toHaveBeenCalledWith('/facilities/s1', { branch_id: 'b1' });
  });
});
