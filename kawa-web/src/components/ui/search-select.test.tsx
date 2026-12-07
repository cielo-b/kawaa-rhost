import { fireEvent, render, screen } from '@testing-library/react';
import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';

import { SearchSelect } from './search-select';
import { SEARCH_THRESHOLD, Select, shouldSearch } from './select';

const sites = [
  { value: 'k', label: 'Kinigi', hint: 'KIN' },
  { value: 'm', label: 'Mushubati', hint: 'MUS' },
  { value: 'n', label: 'Nyabihu', hint: 'NYA' },
];

/** The select as a page would hold it, so a choice shows up in the box. */
function Harness({ onChange = () => {} }: { onChange?: (v: string) => void }) {
  const [value, setValue] = useState('');
  return (
    <SearchSelect
      aria-label="Site"
      value={value}
      placeholder="Choose a site"
      options={sites}
      onChange={(v) => {
        setValue(v);
        onChange(v);
      }}
    />
  );
}

const box = () => screen.getByRole('combobox', { name: 'Site' }) as HTMLInputElement;
const optionNames = () => screen.queryAllByRole('option').map((o) => o.textContent);

describe('SearchSelect', () => {
  it('is closed until asked, then lists every option', () => {
    render(<Harness />);
    expect(box().getAttribute('aria-expanded')).toBe('false');
    expect(screen.queryByRole('listbox')).toBeNull();
    fireEvent.click(box());
    expect(box().getAttribute('aria-expanded')).toBe('true');
    expect(screen.getByRole('listbox', { name: 'Site' })).toBeTruthy();
    expect(optionNames()).toEqual(['KinigiKIN', 'MushubatiMUS', 'NyabihuNYA']);
  });

  it('narrows the list as you type, whatever the capitals, and by the hint too', () => {
    render(<Harness />);
    fireEvent.click(box());
    fireEvent.change(box(), { target: { value: 'MUSH' } });
    expect(optionNames()).toEqual(['MushubatiMUS']);
    fireEvent.change(box(), { target: { value: 'nya' } });
    expect(optionNames()).toEqual(['NyabihuNYA']);
  });

  it('says so when nothing matches, without an empty list', () => {
    render(<Harness />);
    fireEvent.click(box());
    fireEvent.change(box(), { target: { value: 'zzz' } });
    expect(screen.queryByRole('listbox')).toBeNull();
    expect(screen.getByRole('status').textContent).toContain('zzz');
    // With no list there is nothing to be expanded or to control, or a screen reader is sent nowhere.
    expect(box().getAttribute('aria-expanded')).toBe('false');
    expect(box().hasAttribute('aria-controls')).toBe(false);
  });

  it('chooses with the arrow keys and Enter, and shows the choice when it closes', () => {
    const onChange = vi.fn();
    render(<Harness onChange={onChange} />);
    fireEvent.keyDown(box(), { key: 'ArrowDown' }); // opens
    fireEvent.keyDown(box(), { key: 'ArrowDown' });
    fireEvent.keyDown(box(), { key: 'Enter' });
    expect(onChange).toHaveBeenCalledWith('m');
    expect(box().value).toBe('Mushubati');
    expect(box().getAttribute('aria-expanded')).toBe('false');
  });

  it('points at the active option, so a screen reader reads each as the keys move', () => {
    render(<Harness />);
    fireEvent.click(box());
    const active = () => box().getAttribute('aria-activedescendant');
    expect(document.getElementById(active()!)?.textContent).toContain('Kinigi');
    fireEvent.keyDown(box(), { key: 'ArrowDown' });
    expect(document.getElementById(active()!)?.textContent).toContain('Mushubati');
    fireEvent.keyDown(box(), { key: 'ArrowUp' });
    expect(document.getElementById(active()!)?.textContent).toContain('Kinigi');
  });

  it('chooses by a click, and marks the chosen one as selected', () => {
    const onChange = vi.fn();
    render(<Harness onChange={onChange} />);
    fireEvent.click(box());
    fireEvent.click(screen.getByRole('option', { name: /Nyabihu/ }));
    expect(onChange).toHaveBeenCalledWith('n');
    fireEvent.click(box());
    expect(screen.getByRole('option', { name: /Nyabihu/ }).getAttribute('aria-selected')).toBe(
      'true',
    );
    expect(screen.getByRole('option', { name: /Kinigi/ }).getAttribute('aria-selected')).toBe(
      'false',
    );
  });

  it('closes on Escape without choosing, and keeps the Escape from closing a dialog around it', () => {
    const onChange = vi.fn();
    const outside = vi.fn();
    render(
      <div onKeyDown={outside}>
        <Harness onChange={onChange} />
      </div>,
    );
    fireEvent.click(box());
    fireEvent.keyDown(box(), { key: 'Escape' });
    expect(box().getAttribute('aria-expanded')).toBe('false');
    expect(onChange).not.toHaveBeenCalled();
    expect(outside).not.toHaveBeenCalled();
    // With nothing open, Escape is left for whatever is around it.
    fireEvent.keyDown(box(), { key: 'Escape' });
    expect(outside).toHaveBeenCalledTimes(1);
  });

  it('does not submit the form it sits in when Enter chooses', () => {
    const submit = vi.fn((e: React.FormEvent) => e.preventDefault());
    render(
      <form onSubmit={submit}>
        <Harness />
      </form>,
    );
    fireEvent.click(box());
    const event = new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true });
    box().dispatchEvent(event);
    expect(event.defaultPrevented).toBe(true);
  });

  it('draws groups as groups, with their names', () => {
    render(
      <SearchSelect
        aria-label="Account"
        value=""
        onChange={() => {}}
        groups={[
          { label: 'Income', options: [{ value: 'g', label: 'Grants' }] },
          {
            label: 'Expenses',
            options: [
              { value: 'f', label: 'Fuel' },
              { value: 'p', label: 'Power' },
            ],
          },
        ]}
      />,
    );
    fireEvent.click(screen.getByRole('combobox', { name: 'Account' }));
    expect(screen.getAllByRole('group').map((g) => g.getAttribute('aria-label'))).toEqual([
      'Income',
      'Expenses',
    ]);
    expect(screen.getAllByRole('option')).toHaveLength(3);
  });

  it('draws only the first hundred of a very long list, and says to keep typing', () => {
    const many = Array.from({ length: 250 }, (_, i) => ({ value: `v${i}`, label: `Sector ${i}` }));
    render(<SearchSelect aria-label="Sector" value="" onChange={() => {}} options={many} />);
    fireEvent.click(screen.getByRole('combobox', { name: 'Sector' }));
    expect(screen.getAllByRole('option')).toHaveLength(100);
    expect(screen.getByText(/Showing the first 100 of 250/)).toBeTruthy();
    fireEvent.change(screen.getByRole('combobox', { name: 'Sector' }), {
      target: { value: 'Sector 24' },
    });
    expect(screen.getAllByRole('option').length).toBeLessThan(100);
    expect(screen.queryByText(/Showing the first/)).toBeNull();
  });

  it('shows the placeholder until something is chosen, and cannot be opened when disabled', () => {
    render(
      <SearchSelect
        aria-label="Site"
        value=""
        placeholder="Choose a site"
        options={sites}
        disabled
        onChange={() => {}}
      />,
    );
    expect(box().value).toBe('Choose a site');
    fireEvent.click(box());
    expect(box().getAttribute('aria-expanded')).toBe('false');
  });
});

describe('Select', () => {
  const some = (n: number) =>
    Array.from({ length: n }, (_, i) => ({ value: `v${i}`, label: `Option ${i}` }));

  it('searches only a list longer than the threshold', () => {
    expect(shouldSearch(SEARCH_THRESHOLD)).toBe(false);
    expect(shouldSearch(SEARCH_THRESHOLD + 1)).toBe(true);
    expect(shouldSearch(3, true)).toBe(true);
    expect(shouldSearch(300, false)).toBe(false);
  });

  it('is the browser’s own dropdown for a short list', () => {
    render(
      <Select
        aria-label="Method"
        value="v1"
        options={some(SEARCH_THRESHOLD)}
        onChange={() => {}}
      />,
    );
    const select = screen.getByRole('combobox', { name: 'Method' });
    expect(select.tagName).toBe('SELECT');
  });

  it('can be searched once the list is long', () => {
    render(
      <Select
        aria-label="Sector"
        value=""
        options={some(SEARCH_THRESHOLD + 1)}
        onChange={() => {}}
      />,
    );
    expect(screen.getByRole('combobox', { name: 'Sector' }).tagName).toBe('INPUT');
  });

  it('counts the options in groups too', () => {
    render(
      <Select
        aria-label="Account"
        value=""
        groups={[
          { label: 'A', options: some(6) },
          { label: 'B', options: some(5).map((o) => ({ ...o, value: `b${o.value}` })) },
        ]}
        onChange={() => {}}
      />,
    );
    expect(screen.getByRole('combobox', { name: 'Account' }).tagName).toBe('INPUT');
  });

  it('does not count the empty choice towards the length, and lets the field be cleared', () => {
    const onChange = vi.fn();
    render(
      <Select
        aria-label="Site"
        value="v1"
        placeholder="Any site"
        options={some(SEARCH_THRESHOLD)}
        onChange={onChange}
      />,
    );
    const select = screen.getByRole('combobox', { name: 'Site' }) as HTMLSelectElement;
    expect(select.tagName).toBe('SELECT');
    expect(select.options).toHaveLength(SEARCH_THRESHOLD + 1);
    fireEvent.change(select, { target: { value: '' } });
    expect(onChange).toHaveBeenCalledWith('');
  });

  it('offers the empty choice in a searched list too, so it can be cleared', () => {
    const onChange = vi.fn();
    render(
      <Select
        aria-label="Site"
        value="v3"
        placeholder="Any site"
        options={some(SEARCH_THRESHOLD + 5)}
        onChange={onChange}
      />,
    );
    fireEvent.click(screen.getByRole('combobox', { name: 'Site' }));
    fireEvent.click(screen.getByRole('option', { name: 'Any site' }));
    expect(onChange).toHaveBeenCalledWith('');
  });
});
