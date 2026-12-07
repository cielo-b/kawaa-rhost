import { fireEvent, render, screen } from '@testing-library/react';
import { useState } from 'react';
import { describe, expect, it } from 'vitest';

import { Tabs } from './tabs';

function Demo() {
  const [value, setValue] = useState('a');
  return (
    <Tabs
      label="Things"
      value={value}
      onChange={setValue}
      items={[
        { id: 'a', label: 'First', content: <p>first panel</p> },
        { id: 'b', label: 'Second', count: 3, content: <p>second panel</p> },
        { id: 'c', label: 'Third', content: <p>third panel</p> },
      ]}
    />
  );
}

describe('Tabs', () => {
  it('shows only the selected panel, tied to its tab', () => {
    render(<Demo />);
    expect(screen.getByRole('tablist', { name: 'Things' })).toBeTruthy();
    expect(screen.getByRole('tab', { name: 'First' }).getAttribute('aria-selected')).toBe('true');
    expect(screen.getByRole('tabpanel', { name: 'First' }).textContent).toBe('first panel');
    expect(screen.queryByText('second panel')).toBeNull();
  });

  it('opens a tab on click and shows its count', () => {
    render(<Demo />);
    fireEvent.click(screen.getByRole('tab', { name: /Second/ }));
    expect(screen.getByText('second panel')).toBeTruthy();
    expect(screen.getByRole('tab', { name: /Second/ }).textContent).toContain('3');
  });

  it('keeps only the selected tab in the tab order and moves with the arrow keys', () => {
    render(<Demo />);
    const first = screen.getByRole('tab', { name: 'First' });
    expect(first.tabIndex).toBe(0);
    expect(screen.getByRole('tab', { name: /Second/ }).tabIndex).toBe(-1);

    fireEvent.keyDown(first, { key: 'ArrowRight' });
    expect(screen.getByText('second panel')).toBeTruthy();
    expect(document.activeElement).toBe(screen.getByRole('tab', { name: /Second/ }));

    fireEvent.keyDown(document.activeElement as Element, { key: 'End' });
    expect(screen.getByText('third panel')).toBeTruthy();
    fireEvent.keyDown(document.activeElement as Element, { key: 'ArrowRight' });
    expect(screen.getByText('first panel')).toBeTruthy(); // wraps round
    fireEvent.keyDown(document.activeElement as Element, { key: 'ArrowLeft' });
    expect(screen.getByText('third panel')).toBeTruthy();
  });
});
