import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import { Button, LinkButton } from './button';

describe('Button and LinkButton', () => {
  it('renders an action as a <button> that reports presses', async () => {
    const hit = vi.fn();
    render(<Button onPress={hit}>Do it</Button>);

    const button = screen.getByRole('button', { name: 'Do it' });
    expect(button).toBeInstanceOf(HTMLButtonElement);
    expect((button as HTMLButtonElement).type).toBe('button');
    button.click();
    expect(hit).toHaveBeenCalledOnce();
  });

  it('renders navigation as a real <a href>, so the browser can follow it', () => {
    // The bug this guards against: a <button> inside an <a> is invalid HTML and
    // the browser runs the button's activation instead of following the link,
    // so the control looks enabled and does nothing at all.
    render(
      <LinkButton href="/sites/new" variant="ghost">
        Add site
      </LinkButton>,
    );

    const link = screen.getByRole('link', { name: 'Add site' });
    expect(link.getAttribute('href')).toBe('/sites/new');
    expect(link.querySelector('button')).toBeNull();
  });

  it('shows a spinner and refuses presses while busy', () => {
    const hit = vi.fn();
    render(
      <Button busy onPress={hit}>
        Saving
      </Button>,
    );

    const button = screen.getByRole('button', { name: 'Saving' });
    expect(button.getAttribute('aria-busy')).toBe('true');
    expect((button as HTMLButtonElement).disabled).toBe(true);
    button.click();
    expect(hit).not.toHaveBeenCalled();
  });
});

describe('page sources', () => {
  /**
   * Every page source, read at build time by Vite rather than through node:fs,
   * so the test runs in the same browser-like environment as the rest.
   */
  interface GlobbingMeta {
    glob(
      pattern: string,
      options: { query: string; import: string; eager: true },
    ): Record<string, string>;
  }

  const sources = (import.meta as unknown as GlobbingMeta).glob('../../app/**/*.tsx', {
    query: '?raw',
    import: 'default',
    eager: true,
  });

  it('never nest a button inside a link', () => {
    // The browser runs a nested button's activation instead of following the
    // link, so such a control looks enabled and does nothing. 14 of them
    // shipped in the first version of this dashboard; this keeps them out.
    const offenders = Object.entries(sources)
      .filter(([path]) => !path.includes('.test.'))
      .filter(([, code]) => /<Link\s[^>]*>[\s\S]{0,200}?<Button[\s>]/.test(code))
      .map(([path]) => path);
    expect(offenders, 'use <LinkButton href="…"> for navigation').toEqual([]);
  });

  it('reads the page sources at all, so the check above cannot pass vacuously', () => {
    expect(Object.keys(sources).length).toBeGreaterThan(5);
  });
});
