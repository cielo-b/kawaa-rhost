import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { Attachments } from './attachments';

import type { Attachment } from '@/lib/models';

const files: Attachment[] = [
  {
    id: 'a1',
    owner_type: 'expense',
    owner_id: 'e1',
    file_name: 'fuel.png',
    content_type: 'image/png',
    size_bytes: 2048,
    uploaded_by: 'me',
    uploaded_by_name: 'Alice',
    uploaded_at: '2026-11-30T08:00:00Z',
  },
  {
    id: 'a2',
    owner_type: 'expense',
    owner_id: 'e1',
    file_name: 'invoice.pdf',
    content_type: 'application/pdf',
    size_bytes: 300000,
    uploaded_by: 'someone-else',
    uploaded_by_name: 'Bob',
    uploaded_at: '2026-11-29T08:00:00Z',
  },
];

const api = vi.hoisted(() => ({
  items: vi.fn(),
  upload: vi.fn(),
  delete: vi.fn(),
  file: vi.fn(),
}));
vi.mock('@/lib/api', () => ({ api }));
vi.mock('@/lib/session', () => ({ useSession: () => ({ user: { id: 'me' } }) }));

beforeEach(() => {
  api.items.mockReset().mockResolvedValue(files);
  api.upload.mockReset().mockResolvedValue({});
  api.delete.mockReset().mockResolvedValue(undefined);
});

describe('Attachments', () => {
  it('lists each file with its size and who attached it', async () => {
    render(<Attachments ownerType="expense" ownerId="e1" canAttach />);
    expect(await screen.findByText('fuel.png', { selector: 'p' })).toBeTruthy();
    expect(screen.getByText(/2 KB · Alice/)).toBeTruthy();
    expect(screen.getByText(/293 KB · Bob/)).toBeTruthy();
    expect(api.items).toHaveBeenCalledWith('/attachments', {
      owner_type: 'expense',
      owner_id: 'e1',
    });
  });

  it('offers Remove only on a file the person attached', async () => {
    render(<Attachments ownerType="expense" ownerId="e1" canAttach />);
    await screen.findByText('fuel.png', { selector: 'p' });
    expect(screen.getByRole('button', { name: 'Remove fuel.png' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Remove invoice.pdf' })).toBeNull();
  });

  it('removes a file and reloads the list', async () => {
    const changed = vi.fn();
    render(<Attachments ownerType="expense" ownerId="e1" canAttach onChanged={changed} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Remove fuel.png' }));
    await waitFor(() => expect(api.delete).toHaveBeenCalledWith('/attachments/a1'));
    await waitFor(() => expect(changed).toHaveBeenCalled());
    expect(api.items).toHaveBeenCalledTimes(2);
  });

  it('attaches a chosen file to the record', async () => {
    render(<Attachments ownerType="expense" ownerId="e1" canAttach />);
    await screen.findByText('fuel.png', { selector: 'p' });
    const attach = screen.getByRole('button', { name: 'Attach' });
    expect((attach as HTMLButtonElement).disabled).toBe(true);
    const slip = new File(['x'], 'new.png', { type: 'image/png' });
    fireEvent.change(screen.getByLabelText('Attach another'), { target: { files: [slip] } });
    fireEvent.click(screen.getByRole('button', { name: 'Attach' }));
    await waitFor(() =>
      expect(api.upload).toHaveBeenCalledWith(
        '/attachments',
        { owner_type: 'expense', owner_id: 'e1' },
        slip,
      ),
    );
  });

  it('only shows what is attached to someone who may not attach', async () => {
    render(<Attachments ownerType="expense" ownerId="e1" canAttach={false} />);
    await screen.findByText('fuel.png', { selector: 'p' });
    expect(screen.queryByLabelText('Attach another')).toBeNull();
  });

  it('says so when nothing is attached', async () => {
    api.items.mockResolvedValue([]);
    render(<Attachments ownerType="expense" ownerId="e1" canAttach={false} />);
    expect(await screen.findByText('Nothing is attached yet.')).toBeTruthy();
  });
});
