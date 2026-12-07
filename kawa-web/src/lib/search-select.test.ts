import { describe, expect, it } from 'vitest';

import { fold, flatten, labelOf, matching } from './search-select';

const rows = flatten(
  [{ value: '', label: 'Any site' }],
  [
    {
      label: 'Collection sites',
      options: [
        { value: 'k', label: 'Kinigi', hint: 'KIN' },
        { value: 'm', label: 'Mushubati', hint: 'MUS' },
        { value: 'e', label: 'Éric Habimana' },
      ],
    },
    { label: 'Stations', options: [{ value: 'w', label: 'Rutsiro Washing Station', hint: 'WS1' }] },
  ],
);

describe('fold', () => {
  it('ignores capitals and accents', () => {
    expect(fold('Éric HABIMANA')).toBe('eric habimana');
  });
});

describe('flatten', () => {
  it('lists the plain options first, then each group, remembering the heading', () => {
    expect(rows.map((r) => [r.option.value, r.group])).toEqual([
      ['', null],
      ['k', 'Collection sites'],
      ['m', 'Collection sites'],
      ['e', 'Collection sites'],
      ['w', 'Stations'],
    ]);
  });
});

describe('matching', () => {
  const values = (q: string) => matching(rows, q).map((r) => r.option.value);

  it('keeps everything when nothing is typed', () => {
    expect(values('')).toHaveLength(5);
    expect(values('   ')).toHaveLength(5);
  });

  it('finds part of a word, in any capitals', () => {
    expect(values('kin')).toEqual(['k']);
    expect(values('MUSHU')).toEqual(['m']);
  });

  it('finds an accented name without typing the accent, and the other way round', () => {
    expect(values('eric')).toEqual(['e']);
    expect(values('Éric')).toEqual(['e']);
  });

  it('wants every word, in any order', () => {
    expect(values('habimana eric')).toEqual(['e']);
    expect(values('washing rutsiro')).toEqual(['w']);
    expect(values('washing kinigi')).toEqual([]);
  });

  it('searches the hint too, such as a site code', () => {
    expect(values('ws1')).toEqual(['w']);
    expect(values('mus')).toEqual(['m']);
  });

  it('finds nothing for a word that is not there', () => {
    expect(values('zzz')).toEqual([]);
  });
});

describe('labelOf', () => {
  it('names the chosen value, and shows the placeholder when none is chosen', () => {
    expect(labelOf(rows, 'k')).toBe('Kinigi');
    expect(labelOf([], '', 'Choose…')).toBe('Choose…');
    expect(labelOf(rows, 'unknown')).toBe('');
  });
});
