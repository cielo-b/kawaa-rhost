import { fireEvent, render, screen } from '@testing-library/react';
import { useState } from 'react';
import { describe, expect, it } from 'vitest';

import { SlipPicker } from './slip-picker';

function Harness({ seen }: { seen: (f: File | null) => void }) {
  const [file, setFile] = useState<File | null>(null);
  return (
    <SlipPicker
      file={file}
      onChange={(f) => {
        setFile(f);
        seen(f);
      }}
    />
  );
}

const pick = (file: File) =>
  fireEvent.change(screen.getByLabelText('Payment slip or receipt'), { target: { files: [file] } });

describe('SlipPicker', () => {
  it('holds a photo and says what it is', () => {
    const seen: (File | null)[] = [];
    render(<Harness seen={(f) => seen.push(f)} />);
    pick(new File(['x'.repeat(2048)], 'slip.png', { type: 'image/png' }));
    expect(seen.at(-1)?.name).toBe('slip.png');
    expect(screen.getByText('slip.png · 2 KB')).toBeTruthy();
  });

  it('refuses another kind of file and says why', () => {
    const seen: (File | null)[] = [];
    render(<Harness seen={(f) => seen.push(f)} />);
    pick(new File(['<html>'], 'page.html', { type: 'text/html' }));
    expect(seen.at(-1)).toBeNull();
    expect(screen.getByText(/photo \(JPEG, PNG or WebP\) or a PDF/)).toBeTruthy();
    expect(screen.getByLabelText('Payment slip or receipt').getAttribute('aria-invalid')).toBe(
      'true',
    );
  });

  it('refuses a file that is too large', () => {
    render(<Harness seen={() => {}} />);
    pick(new File([new Uint8Array(5 * 1024 * 1024 + 1)], 'big.pdf', { type: 'application/pdf' }));
    expect(screen.getByText(/too large/)).toBeTruthy();
  });

  it('lets the choice be taken back', () => {
    const seen: (File | null)[] = [];
    render(<Harness seen={(f) => seen.push(f)} />);
    pick(new File(['x'], 'slip.pdf', { type: 'application/pdf' }));
    fireEvent.click(screen.getByRole('button', { name: 'Remove the file' }));
    expect(seen.at(-1)).toBeNull();
    expect(screen.queryByRole('button', { name: 'Remove the file' })).toBeNull();
  });
});
