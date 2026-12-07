import { describe, expect, it } from 'vitest';

import { creatableLevelOptions } from './admin';

describe('creatableLevelOptions', () => {
  it('offers what the server says, in a stable order', () => {
    expect(creatableLevelOptions(['national', 'system'])).toEqual([
      { value: 'system', label: 'System' },
      { value: 'national', label: 'National' },
    ]);
  });

  it('offers nothing to someone who may appoint no administrators', () => {
    // Which is everyone but a system administrator: the API sends an empty
    // creatable_admin_levels, and the form then says so rather than guessing.
    expect(creatableLevelOptions([])).toEqual([]);
  });

  it('offers only the tier it was given', () => {
    expect(creatableLevelOptions(['national'])).toEqual([{ value: 'national', label: 'National' }]);
  });
});
