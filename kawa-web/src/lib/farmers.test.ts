import { describe, expect, it } from 'vitest';

import type { DuplicateCandidate } from './models';
import {
  blocksRegistration,
  describeReasons,
  eudrNote,
  hasPlot,
  isTooShort,
  searchTerm,
  isHardDuplicate,
  similarityPercent,
} from './farmers';

function candidate(reasons: DuplicateCandidate['reasons'], similarity = 0.9): DuplicateCandidate {
  return {
    farmer_id: 'f1',
    farmer_number: 'F000001',
    full_name: 'Mukamana Jeanne',
    village: 'Nyarusiza',
    home_facility_id: 's1',
    similarity,
    reasons,
  };
}

describe('isHardDuplicate', () => {
  it('treats a matching national ID as proof, not a resemblance', () => {
    // The API refuses this however the registrar answers: two people do not
    // share one national ID.
    expect(isHardDuplicate(candidate(['same_national_id']))).toBe(true);
  });

  it('treats everything else as a judgement for the registrar', () => {
    expect(isHardDuplicate(candidate(['same_phone']))).toBe(false);
    expect(isHardDuplicate(candidate(['very_similar_name']))).toBe(false);
    expect(isHardDuplicate(candidate(['similar_name_same_village']))).toBe(false);
  });

  it('is hard when a national ID match is one reason among several', () => {
    expect(isHardDuplicate(candidate(['same_phone', 'same_national_id']))).toBe(true);
  });
});

describe('blocksRegistration', () => {
  it('blocks when any candidate shares a national ID', () => {
    expect(blocksRegistration([candidate(['same_phone']), candidate(['same_national_id'])])).toBe(
      true,
    );
  });

  it('does not block on resemblance alone, which is the registrar’s call', () => {
    expect(blocksRegistration([candidate(['very_similar_name'])])).toBe(false);
  });

  it('does not block when nothing was found', () => {
    expect(blocksRegistration([])).toBe(false);
  });
});

describe('describeReasons', () => {
  it('reads the codes as words, and lists them when several apply', () => {
    expect(describeReasons(candidate(['same_phone']))).toBe('Same phone number');
    expect(describeReasons(candidate(['same_phone', 'very_similar_name']))).toBe(
      'Same phone number · Very similar name',
    );
  });

  it('is empty when the API gave no reason', () => {
    expect(describeReasons(candidate([]))).toBe('');
  });
});

describe('similarityPercent', () => {
  it('rounds the score for a human to weigh', () => {
    expect(similarityPercent(candidate(['very_similar_name'], 0.912))).toBe(91);
    expect(similarityPercent(candidate(['very_similar_name'], 1))).toBe(100);
    expect(similarityPercent(candidate(['same_phone'], 0))).toBe(0);
  });
});

describe('hasPlot', () => {
  it('needs a name, because that is all the API requires and demands', () => {
    expect(hasPlot('Hill plot')).toBe(true);
    // A tree count with no plot name is an unfinished thought; sending it
    // would be refused for the missing name.
    expect(hasPlot('')).toBe(false);
    expect(hasPlot('   ')).toBe(false);
  });
});

describe('eudrNote', () => {
  it('says what a plot still needs', () => {
    expect(eudrNote('location_required')).toMatch(/coordinates/);
    expect(eudrNote('polygon_required')).toMatch(/boundary/);
  });

  it('says nothing when the plot is complete', () => {
    expect(eudrNote('ok')).toBeNull();
    expect(eudrNote('anything else')).toBeNull();
  });
});

describe('searchTerm', () => {
  it('waits for three characters, not counting the spaces around them', () => {
    expect(searchTerm('mu')).toBe('');
    expect(searchTerm('  mu  ')).toBe('');
    expect(searchTerm(' muk ')).toBe('muk');
    expect(searchTerm('F000123')).toBe('F000123');
  });

  it('asks for more only once something is typed', () => {
    expect(isTooShort('')).toBe(false);
    expect(isTooShort('   ')).toBe(false);
    expect(isTooShort('m')).toBe(true);
    expect(isTooShort('muk')).toBe(false);
  });
});
