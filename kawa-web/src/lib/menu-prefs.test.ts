import { describe, expect, it } from 'vitest';

import { groupOpen, parsePrefs } from './menu-prefs';

describe('parsePrefs', () => {
  it('starts with nothing chosen, even from nonsense', () => {
    expect(parsePrefs(null)).toEqual({ groups: {} });
    expect(parsePrefs('{oops')).toEqual({ groups: {} });
    expect(parsePrefs('null')).toEqual({ groups: {} });
  });
});

describe('groupOpen', () => {
  const none = parsePrefs(null);

  it('opens only the current group of a long menu, and all of a short one', () => {
    expect(groupOpen(none, 'Finance', false, 25)).toBe(false);
    expect(groupOpen(none, 'Finance', true, 25)).toBe(true);
    expect(groupOpen(none, 'Finance', false, 5)).toBe(true);
  });

  it('keeps what the user chose over the default', () => {
    const chosen = { groups: { Finance: false, People: true } };
    expect(groupOpen(chosen, 'Finance', true, 25)).toBe(false);
    expect(groupOpen(chosen, 'People', false, 25)).toBe(true);
  });
});
