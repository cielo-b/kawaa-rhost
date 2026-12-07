import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import { Modal } from './modal';

describe('Modal', () => {
  it('shows its content in a dialog with a name', () => {
    render(<Modal label="Weigh coffee" onClose={() => {}}><p>The form</p></Modal>);
    expect(screen.getByRole('dialog', { name: 'Weigh coffee' })).toBeTruthy();
    expect(screen.getByText('The form')).toBeTruthy();
  });

  it('asks to close on Escape, and on a click outside the form but not inside it', () => {
    const onClose = vi.fn();
    render(<Modal label="Weigh coffee" onClose={onClose}><p>The form</p></Modal>);
    const dialog = screen.getByRole('dialog', { name: 'Weigh coffee' });
    fireEvent.click(screen.getByText('The form'));
    expect(onClose).not.toHaveBeenCalled();
    fireEvent.click(dialog);
    expect(onClose).toHaveBeenCalledTimes(1);
    fireEvent(dialog, new Event('cancel', { cancelable: true }));
    expect(onClose).toHaveBeenCalledTimes(2);
  });

  it('shows a failure at the top of the dialog, where it can be seen, and nothing when there is none', () => {
    const { rerender } = render(<Modal label="Record an expense" onClose={() => {}} error="That category is no longer used."><p>The form</p></Modal>);
    const dialog = screen.getByRole('dialog', { name: 'Record an expense' });
    expect(dialog.contains(screen.getByRole('alert'))).toBe(true);
    expect(screen.getByRole('alert').textContent).toBe('That category is no longer used.');
    rerender(<Modal label="Record an expense" onClose={() => {}}><p>The form</p></Modal>);
    expect(screen.queryByRole('alert')).toBeNull();
  });
});
