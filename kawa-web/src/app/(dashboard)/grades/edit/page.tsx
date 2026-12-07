'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';

import { Guard } from '@/components/guards';
import { Button, LinkButton } from '@/components/ui/button';
import { SelectField, TextField } from '@/components/ui/fields';
import { Banner, Card, Loading, PageHeader } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { maxLength, pattern, required, useForm } from '@/lib/form';
import { COFFEE_FORMS, COFFEE_FORM_PLACES, labelFor, type Grade } from '@/lib/models';
import { ApiError, errorMessage } from '@/lib/problem';
import { useQueryParam } from '@/lib/query-param';
import { useResource } from '@/lib/resource';

export default function GradeEditPage() {
  return (
    <Guard permissions={['grade.manage']}>
      <GradeEdit />
    </Guard>
  );
}

type Values = {
  name: string;
  description: string;
  sort_order: string;
  status: string;
};

const SERVER_FIELDS: Record<string, keyof Values> = {
  name: 'name',
  description: 'description',
  sort_order: 'sort_order',
  status: 'status',
};

const STATUSES = [
  { value: 'active', label: 'Active' },
  { value: 'inactive', label: 'Inactive' },
];

/** Waits for the grade so the form opens on what is saved. */
function GradeEdit() {
  const id = useQueryParam('id');
  const grades = useResource<Grade[]>(() => api.items<Grade>('/grades'), [], []);

  if (!id) {
    return (
      <>
        <PageHeader title="Edit grade" />
        <Banner kind="warn">No grade was chosen.</Banner>
        <div className="mt-4">
          <LinkButton href="/grades" variant="ghost">
            Back to grades
          </LinkButton>
        </div>
      </>
    );
  }

  if (grades.isLoading) return <Loading label="Loading grade…" />;
  if (grades.error) return <Banner kind="danger">{errorMessage(grades.error)}</Banner>;

  const grade = grades.value.find((g) => g.id === id);
  if (!grade) return <Banner kind="warn">This grade was not found.</Banner>;

  return <GradeForm grade={grade} />;
}

/**
 * Changing a grade: its name, what the graders should be judging, where it
 * sits in a list, and whether it is still bought.
 *
 * The code, the coffee and the stage are not here, and the API will not change
 * them. Every delivery ever bought at this grade points at it, so a grade whose
 * code or stage changed would silently rewrite what those deliveries were: "A"
 * at the collection site and "A" at the dry mill are different gradings of
 * different coffee.
 *
 * Deactivating is how a grade stops being used. There is no delete, for the
 * same reason — the history has to stay readable.
 */
function GradeForm({ grade }: { grade: Grade }) {
  const router = useRouter();
  const [failure, setFailure] = useState('');

  const form = useForm<Values>({
    initial: {
      name: grade.name,
      description: grade.description ?? '',
      sort_order: String(grade.sort_order),
      status: grade.status,
    },
    rules: {
      name: [required('Give the grade a name.'), maxLength(100)],
      description: [maxLength(1000)],
      sort_order: [pattern(/^\d{1,4}$/, 'A whole number from 0 to 1000.')],
      status: [required()],
    },
    onSubmit: async (v) => {
      setFailure('');
      const order = Number(v.sort_order || '0');
      if (!Number.isInteger(order) || order < 0 || order > 1000) {
        return {
          kind: 'invalid',
          message: 'The order must be a whole number from 0 to 1000.',
          field: 'sort_order' as const,
        };
      }
      try {
        await api.patch<Grade>(`/grades/${grade.id}`, {
          name: v.name.trim(),
          description: v.description.trim(),
          sort_order: order,
          status: v.status,
        });
        router.push('/grades');
        return;
      } catch (e) {
        if (e instanceof ApiError && e.fields.length) {
          return e.fields.map((fe) => ({
            kind: 'server',
            message: fe.message,
            field: SERVER_FIELDS[fe.field] ?? ('name' as const),
          }));
        }
        setFailure(errorMessage(e));
        return;
      }
    },
  });

  return (
    <>
      <PageHeader
        title={grade.name}
        subtitle={`${grade.code} · ${labelFor(COFFEE_FORMS, grade.coffee_form)} at the ${labelFor(
          COFFEE_FORM_PLACES,
          grade.coffee_form,
        ).toLowerCase()} · ${grade.coffee_type}`}
      />

      <form onSubmit={form.submit} className="flex max-w-2xl flex-col gap-5" noValidate>
        <Card>
          <div className="grid gap-4 sm:grid-cols-2">
            <TextField field={form.field('name')} label="Name" />
            <SelectField
              field={form.field('status')}
              label="Status"
              options={STATUSES}
              hint="Inactive stops the grade being priced or bought, and keeps every delivery already recorded at it."
            />
            <TextField
              field={form.field('sort_order')}
              label="Order in lists"
              inputMode="numeric"
              hint="Lower comes first, so the best grade can lead the price board."
            />
            <TextField
              field={form.field('description')}
              label="Description"
              placeholder={
                grade.coffee_form === 'green'
                  ? 'Screen 15+, max 5 defects'
                  : 'Ripe, no defects, floats removed'
              }
              hint="What the graders should be judging. It is the quality standard in words."
            />
          </div>
          <p className="mt-4 text-sm text-muted">
            The code ({grade.code}), the coffee ({grade.coffee_type}) and the stage cannot be
            changed: every delivery bought at this grade points at it, and changing those would
            rewrite what was bought.
          </p>
        </Card>

        {failure ? <Banner kind="danger">{failure}</Banner> : null}

        <div className="flex gap-2">
          <Button type="submit" busy={form.submitting}>
            Save changes
          </Button>
          <LinkButton href="/grades" variant="ghost">
            Cancel
          </LinkButton>
        </div>
      </form>
    </>
  );
}
