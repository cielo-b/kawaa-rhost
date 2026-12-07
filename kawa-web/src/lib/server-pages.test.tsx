import { act, renderHook, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import type { Page } from './models';
import { useServerPage } from './server-pages';

const pages: Record<string, Page<string>> = {
  start: { items: ['a', 'b'], next_cursor: 'c1' },
  c1: { items: ['c'], next_cursor: null },
};

describe('useServerPage', () => {
  it('walks forward with the server cursor and back again', async () => {
    const load = vi.fn((cursor: string | null) => Promise.resolve(pages[cursor ?? 'start']!));
    const { result } = renderHook(() => useServerPage(load, 'x'));

    await waitFor(() => expect(result.current.items).toEqual(['a', 'b']));
    expect(result.current.hasNext).toBe(true);
    expect(result.current.hasPrevious).toBe(false);

    act(() => result.current.next());
    await waitFor(() => expect(result.current.items).toEqual(['c']));
    expect(load).toHaveBeenLastCalledWith('c1', 25);
    expect(result.current.page).toBe(2);
    expect(result.current.hasNext).toBe(false);

    act(() => result.current.previous());
    await waitFor(() => expect(result.current.items).toEqual(['a', 'b']));
    expect(result.current.page).toBe(1);
  });

  it('starts again at page one when the filters change', async () => {
    const load = vi.fn((cursor: string | null) => Promise.resolve(pages[cursor ?? 'start']!));
    const { result, rerender } = renderHook(({ key }) => useServerPage(load, key), {
      initialProps: { key: 'x' },
    });
    await waitFor(() => expect(result.current.hasNext).toBe(true));
    act(() => result.current.next());
    await waitFor(() => expect(result.current.page).toBe(2));

    rerender({ key: 'y' });
    await waitFor(() => expect(result.current.page).toBe(1));
    await waitFor(() => expect(result.current.items).toEqual(['a', 'b']));
  });

  it('asks the server for the chosen page size', async () => {
    const load = vi.fn(() => Promise.resolve({ items: [], next_cursor: null }));
    const { result } = renderHook(() => useServerPage(load, 'x'));
    await waitFor(() => expect(load).toHaveBeenCalledWith(null, 25));
    act(() => result.current.setSize(50));
    await waitFor(() => expect(load).toHaveBeenLastCalledWith(null, 50));
  });
});
