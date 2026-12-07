import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { api } from '@/lib/api';
import { UploadForm } from './upload-form';

const choose = (name: string) =>
  fireEvent.change(screen.getByLabelText('App file (.apk)'), {
    target: { files: [new File(['PK'], name)] },
  });

describe('uploading a new version of the app', () => {
  afterEach(() => vi.restoreAllMocks());

  it('sends nothing until the upload is confirmed', async () => {
    const send = vi.spyOn(api, 'sendFile').mockResolvedValue({});
    const uploaded = vi.fn();
    render(<UploadForm replacing onUploaded={uploaded} />);

    choose('app-release.apk');
    fireEvent.click(screen.getByRole('button', { name: 'Upload' }));
    expect(screen.getByText(/instead of the one on the server now/)).toBeTruthy();
    expect(send).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: 'Upload' }));
    await waitFor(() => expect(uploaded).toHaveBeenCalled());
    expect(send.mock.calls[0]?.[0]).toBe('/platform/app/android');
    expect(screen.getByText(/Phones now download this version/)).toBeTruthy();
  });

  it('refuses a file that is not an app, and shows why the server refused one', async () => {
    vi.spyOn(api, 'sendFile').mockRejectedValue(new Error('This is not an Android app file.'));
    render(<UploadForm replacing={false} onUploaded={() => {}} />);

    choose('photo.jpg');
    expect(screen.getByRole('alert').textContent).toMatch(/\.apk/);
    expect(screen.getByRole('button', { name: 'Upload' })).toHaveProperty('disabled', true);

    choose('app.apk');
    fireEvent.click(screen.getByRole('button', { name: 'Upload' }));
    fireEvent.click(screen.getByRole('button', { name: 'Upload' }));
    expect(await screen.findByText('This is not an Android app file.')).toBeTruthy();
  });
});
