import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import { ActionMenu } from './action-menu';

describe('ActionMenu', () => {
  it('opens on click, runs an action and closes', () => {
    const onSelect = vi.fn();
    render(<ActionMenu label="Actions" actions={[{ label: 'Deactivate', onSelect }]} />);
    expect(screen.queryByRole('menu')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Actions' }));
    fireEvent.click(screen.getByRole('menuitem', { name: 'Deactivate' }));
    expect(onSelect).toHaveBeenCalledOnce();
    expect(screen.queryByRole('menu')).toBeNull();
  });

  it('closes on Escape and returns focus to the button', () => {
    render(<ActionMenu label="Actions" actions={[{ label: 'One', onSelect: () => {} }]} />);
    const button = screen.getByRole('button', { name: 'Actions' });
    fireEvent.click(button);
    fireEvent.keyDown(screen.getByRole('menu'), { key: 'Escape' });
    expect(screen.queryByRole('menu')).toBeNull();
    expect(document.activeElement).toBe(button);
  });

  it('does not run a disabled action', () => {
    const onSelect = vi.fn();
    render(<ActionMenu label="Actions" actions={[{ label: 'Off', disabled: true, onSelect }]} />);
    fireEvent.click(screen.getByRole('button', { name: 'Actions' }));
    fireEvent.click(screen.getByRole('menuitem', { name: 'Off' }));
    expect(onSelect).not.toHaveBeenCalled();
  });
});
