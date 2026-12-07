'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { TextField } from '@/components/ui/fields';
import { Banner } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { maxLength, required, useForm } from '@/lib/form';
import { suggestTypeCode } from '@/lib/grades';
import type { CoffeeType } from '@/lib/models';
import { ApiError, errorMessage } from '@/lib/problem';

/**
 * Adding a coffee type: the coffee itself, not a grade of it.
 *
 * A cooperative usually has one — Arabica — and occasionally two. The API
 * wants a code as well as a name, but the code is just the name in capitals,
 * so this asks for the name and fills the code in; anyone who needs a
 * different code can still type one.
 *
 * It lives here rather than in `components/ui` because it fetches, and in a
 * component of its own because two screens need it: the catalog, and the grade
 * form when there is no type to put a grade under.
 */
export function CoffeeTypeForm({
  onCreated,
  submitLabel = 'Add coffee type',
}: {
  onCreated: (created: CoffeeType) => void;
  submitLabel?: string;
}) {
  const [failure, setFailure] = useState('');

  const form = useForm<{ name: string; code: string }>({
    initial: { name: '', code: '' },
    rules: {
      name: [required('What is the coffee called?'), maxLength(100)],
      // Not required: left empty, it is taken from the name.
      code: [maxLength(32)],
    },
    onSubmit: async (v) => {
      setFailure('');
      const code = v.code.trim() ? suggestTypeCode(v.code) : suggestTypeCode(v.name);
      if (!code) {
        return {
          kind: 'invalid',
          message: 'Give the coffee a name with letters or digits in it.',
          field: 'name' as const,
        };
      }
      try {
        const created = await api.post<CoffeeType>('/coffee-types', {
          code,
          name: v.name.trim(),
        });
        onCreated(created);
        return;
      } catch (e) {
        // The one refusal worth naming the field for: the code is taken.
        if (e instanceof ApiError && e.code === 'coffee_type_exists') {
          return {
            kind: 'invalid',
            message: `${code} already exists. Give this one a different code.`,
            field: 'code' as const,
          };
        }
        setFailure(errorMessage(e));
        return;
      }
    },
  });

  // Shown under the code field so it is obvious what will be saved.
  const derived = suggestTypeCode(form.values.name);

  return (
    <form onSubmit={form.submit} className="flex flex-col gap-4" noValidate>
      <div className="grid gap-4 sm:grid-cols-2">
        <TextField field={form.field('name')} label="Name" placeholder="Arabica" />
        <TextField
          field={form.field('code')}
          label="Code"
          placeholder={derived || 'ARABICA'}
          hint={
            derived
              ? `Leave it empty to use ${derived}.`
              : 'Leave it empty to use the name in capitals.'
          }
        />
      </div>
      {failure ? <Banner kind="danger">{failure}</Banner> : null}
      <div>
        <Button type="submit" variant="secondary" busy={form.submitting}>
          {submitLabel}
        </Button>
      </div>
    </form>
  );
}
