import { describe, expect, it } from 'vitest';

import { gradedForms, suggestGrade, suggestGradeName, suggestTypeCode } from './grades';
import type { CoffeeForm, Grade } from './models';

function grade(code: string, coffeeForm: CoffeeForm, sortOrder: number): Grade {
  return {
    id: `${coffeeForm}-${code}`,
    coffee_type_id: 'type-1',
    coffee_type: 'ARABICA',
    coffee_form: coffeeForm,
    code,
    name: `Grade ${code}`,
    description: null,
    sort_order: sortOrder,
    status: 'active',
    is_screen: false,
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
  };
}

describe('suggestGrade', () => {
  it('starts a stage at A, ordered first', () => {
    expect(suggestGrade([], 'cherry')).toEqual({ code: 'A', sortOrder: 0 });
  });

  it('suggests the next free letter and puts it last', () => {
    const existing = [grade('A', 'cherry', 0), grade('B', 'cherry', 10)];
    expect(suggestGrade(existing, 'cherry')).toEqual({ code: 'C', sortOrder: 20 });
  });

  it('fills a gap in the letters rather than running past them', () => {
    // B was retired, so B is the next code to use, not D.
    const existing = [grade('A', 'cherry', 0), grade('C', 'cherry', 20)];
    expect(suggestGrade(existing, 'cherry').code).toBe('B');
  });

  it('counts each stage separately, which is the point of the stage', () => {
    // The dry mill's grades say nothing about what cherry is graded as: a
    // collection site starting fresh still gets A.
    const existing = [grade('A', 'green', 0), grade('AA', 'green', 10)];
    expect(suggestGrade(existing, 'cherry')).toEqual({ code: 'A', sortOrder: 0 });
    // And the green grades are not single letters throughout, so no code is
    // guessed for that stage.
    expect(suggestGrade(existing, 'green').code).toBe('');
    expect(suggestGrade(existing, 'green').sortOrder).toBe(20);
  });

  it('says nothing when the cooperative uses a scheme it cannot predict', () => {
    // Guessing "B" after "SCREEN-15" would be worse than an empty field.
    const existing = [grade('SCREEN-15', 'green', 0)];
    expect(suggestGrade(existing, 'green').code).toBe('');
  });

  it('reads codes case- and space-insensitively', () => {
    const existing = [grade(' a ', 'cherry', 0)];
    expect(suggestGrade(existing, 'cherry').code).toBe('B');
  });

  it('never orders past what the API accepts', () => {
    const existing = [grade('A', 'cherry', 1000)];
    expect(suggestGrade(existing, 'cherry').sortOrder).toBe(1000);
  });

  it('leaves the code empty once every letter is used', () => {
    const existing = [...'ABCDEFGHIJKLMNOPQRSTUVWXYZ'].map((c, i) => grade(c, 'cherry', i * 10));
    expect(suggestGrade(existing, 'cherry').code).toBe('');
  });
});

describe('suggestGradeName', () => {
  it('names a lettered grade the way cooperatives write it', () => {
    expect(suggestGradeName('A')).toBe('Grade A');
    expect(suggestGradeName('b')).toBe('Grade B');
  });

  it('suggests nothing for a code it cannot phrase', () => {
    expect(suggestGradeName('SCREEN-15')).toBe('');
    expect(suggestGradeName('')).toBe('');
  });
});

describe('suggestTypeCode', () => {
  it('is the name in capitals, which is what cooperatives use', () => {
    expect(suggestTypeCode('Arabica')).toBe('ARABICA');
    expect(suggestTypeCode('robusta')).toBe('ROBUSTA');
  });

  it('joins words with an underscore, so the code stays one token', () => {
    expect(suggestTypeCode('Red Bourbon')).toBe('RED_BOURBON');
    expect(suggestTypeCode('  Arabica   Typica  ')).toBe('ARABICA_TYPICA');
  });

  it('drops punctuation rather than carrying it into a key', () => {
    expect(suggestTypeCode('Arabica (washed)')).toBe('ARABICA_WASHED');
    expect(suggestTypeCode('SL-28')).toBe('SL_28');
  });

  it('never leads or trails with an underscore', () => {
    expect(suggestTypeCode('(Arabica)')).toBe('ARABICA');
    expect(suggestTypeCode('- Arabica -')).toBe('ARABICA');
  });

  it('stays inside the 32 characters the API allows', () => {
    const code = suggestTypeCode('A'.repeat(50));
    expect(code.length).toBe(32);
  });

  it('gives nothing for a name with nothing in it', () => {
    expect(suggestTypeCode('')).toBe('');
    expect(suggestTypeCode('   ')).toBe('');
    expect(suggestTypeCode('!!!')).toBe('');
  });
});

describe('gradedForms', () => {
  it('leaves green to the screens where there is a dry mill', () => {
    expect(gradedForms(true).map((f) => f.value)).toEqual([
      'cherry',
      'wet_parchment',
      'dry_parchment',
    ]);
    expect(gradedForms(false).map((f) => f.value)).toContain('green');
  });
});
