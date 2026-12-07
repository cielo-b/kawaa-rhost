'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';

import { CoffeeTypeForm } from '@/components/coffee-type-form';
import { Guard } from '@/components/guards';
import { Button, LinkButton } from '@/components/ui/button';
import { SelectField, TextField } from '@/components/ui/fields';
import { Banner, Card, Loading, PageHeader } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { maxLength, required, useForm } from '@/lib/form';
import { suggestGrade, suggestGradeName, gradedForms } from '@/lib/grades';
import {
  COFFEE_FORMS,
  COFFEE_FORM_PLACES,
  isFarmerBought,
  labelFor,
  type CoffeeForm,
  type CoffeeType,
  type Grade,
} from '@/lib/models';
import { ApiError, errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';

export default function GradeNewPage() {
  return (
    <Guard permissions={['grade.manage']}>
      <GradeNew />
    </Guard>
  );
}

type Values = {
  coffee_type_id: string;
  name: string;
  code: string;
};

const SERVER_FIELDS: Record<string, keyof Values> = {
  coffee_type_id: 'coffee_type_id',
  name: 'name',
  code: 'code',
};

/**
 * Adding a grade, and the coffee type it belongs to if there is none yet.
 *
 * A grade cannot be deleted later — deliveries keep the grade they were bought
 * at — so the code is worth getting right the first time. It is also what the
 * agents see on the phone beside the price, which is why it stays short.
 *
 * Waits for the catalog before opening the form, so the fields can be filled
 * in: `useForm` takes its starting values once, when it mounts.
 */
function GradeNew() {
  const grades = useResource<Grade[]>(() => api.items<Grade>('/grades'), [], []);
  const types = useResource<CoffeeType[]>(() => api.items<CoffeeType>('/coffee-types'), [], []);

  if (grades.isLoading || types.isLoading) return <Loading label="Preparing the form…" />;
  return (
    <GradeStage existing={grades.value} types={types.value} onTypeAdded={() => types.reload()} />
  );
}

/**
 * Where the coffee is graded, chosen first because it decides everything else.
 *
 * A grade belongs to one stage of the chain, and "Grade A" is a different thing
 * at each: at a collection site it is a band of ripe cherry bought from a
 * farmer, at the dry mill it is a screen size of green coffee the cooperative
 * produced itself. Only the farmer-bought stages get a price in a buying
 * season, which is why the choice is a visible step rather than a dropdown
 * buried among the other fields.
 *
 * The form below is keyed on the stage, so choosing one re-opens it with the
 * next free code and sort order for *that* stage's grades.
 */
function GradeStage({
  existing,
  types,
  onTypeAdded,
}: {
  existing: Grade[];
  types: CoffeeType[];
  onTypeAdded: () => void;
}) {
  const [stage, setStage] = useState<CoffeeForm>('cherry');
  const { hasDryMill } = useSession();

  return (
    <>
      <PageHeader
        title="Add grade"
        subtitle="A grade belongs to one coffee type at one stage of the chain. Prices are set per grade, per site."
      />

      {types.length === 0 ? (
        <div className="mb-5 max-w-2xl">
          <Card heading="First, the coffee itself">
            <p className="mb-4 text-sm text-muted">
              A grade belongs to a coffee, and there is none yet. Add the coffee this cooperative
              buys — Arabica, usually — and the grade form opens underneath.
            </p>
            <CoffeeTypeForm onCreated={onTypeAdded} />
          </Card>
        </div>
      ) : null}

      <div className="mb-5 max-w-2xl">
        <Card heading="Where is this coffee graded?">
          <fieldset className="flex flex-col gap-2">
            <legend className="sr-only">Where this coffee is graded</legend>
            {gradedForms(hasDryMill).map((form) => (
              <label
                key={form.value}
                className="flex cursor-pointer items-start gap-3 rounded-field border border-line px-3 py-2.5 hover:bg-brand-soft/40"
              >
                <input
                  type="radio"
                  name="stage"
                  className="mt-1 size-4 accent-brand"
                  checked={stage === form.value}
                  onChange={() => setStage(form.value)}
                />
                <span className="flex-1">
                  <span className="block text-[15px] font-semibold text-ink">
                    {labelFor(COFFEE_FORM_PLACES, form.value)} — {form.label.toLowerCase()}
                  </span>
                  <span className="block text-xs text-muted">{STAGE_HINTS[form.value]}</span>
                </span>
              </label>
            ))}
          </fieldset>
          {hasDryMill ? (
            <p className="mt-3 text-sm text-muted">
              Green coffee is sorted by screen. Register screens on the Dry mill page.
            </p>
          ) : null}
          {!isFarmerBought(stage) ? (
            <div className="mt-4">
              <Banner kind="info">
                Coffee at this stage is produced by the cooperative, not bought from a farmer, so a
                buying season sets no price for this grade. It is still graded, weighed and traced.
              </Banner>
            </div>
          ) : null}
        </Card>
      </div>

      <GradeForm key={stage} stage={stage} existing={existing} types={types} />
    </>
  );
}

/** What happens to the coffee at each stage, so the choice is not just a word. */
const STAGE_HINTS: Record<CoffeeForm, string> = {
  cherry: 'What a farmer carries in and is paid for. Graded by ripeness and floaters.',
  wet_parchment: 'Cherry after pulping, fermentation and washing.',
  dry_parchment: 'Parchment after drying on the beds.',
  green: 'Parchment after hulling and sorting, graded by screen size for export.',
};

function GradeForm({
  stage,
  existing,
  types,
}: {
  stage: CoffeeForm;
  existing: Grade[];
  types: CoffeeType[];
}) {
  const router = useRouter();
  const [failure, setFailure] = useState('');

  const suggestion = suggestGrade(existing, stage);
  const activeTypes = types.filter((t) => t.status === 'active');

  const typeOptions = activeTypes.map((t) => ({ value: t.id, label: `${t.name} (${t.code})` }));
  /**
   * The only coffee there is. A grade has to hang off a type — the API
   * requires it, because Arabica Grade A and Robusta Grade A are priced
   * separately — but with one type there is no choice to make, so the form
   * states it instead of asking.
   */
  const onlyType = activeTypes.length === 1 ? activeTypes[0]! : null;

  const form = useForm<Values>({
    initial: {
      coffee_type_id: onlyType?.id ?? '',
      name: suggestGradeName(suggestion.code),
      code: suggestion.code,
    },
    rules: {
      coffee_type_id: [required('Which coffee is this a grade of?')],
      name: [required('Give the grade a name.'), maxLength(100)],
      code: [required('Give the grade a short code, like A.'), maxLength(32)],
    },
    onSubmit: async (v) => {
      setFailure('');
      try {
        await api.post<Grade>('/grades', {
          coffee_type_id: v.coffee_type_id,
          coffee_form: stage,
          name: v.name.trim(),
          code: v.code.trim(),
          // Not asked for: the order only decides what leads a list, and the
          // next step of ten puts this grade last, which is almost always
          // right. It can be changed later without touching a price.
          sort_order: suggestion.sortOrder,
        });
        router.push('/grades');
        return;
      } catch (e) {
        if (e instanceof ApiError && e.fields.length) {
          return e.fields.map((fe) => ({
            kind: 'server',
            message: fe.message,
            field: SERVER_FIELDS[fe.field] ?? ('code' as const),
          }));
        }
        setFailure(errorMessage(e));
        return;
      }
    },
  });

  return (
    <>
      <form onSubmit={form.submit} className="flex max-w-2xl flex-col gap-5" noValidate>
        <Card heading="The grade">
          <div className="grid gap-4 sm:grid-cols-2">
            <TextField field={form.field('name')} label="Name" placeholder="Grade A" />
            <TextField
              field={form.field('code')}
              label="Code"
              placeholder="A"
              hint={
                suggestion.code
                  ? 'Short: the agents see it on the phone beside the price. The next free code for this stage is filled in.'
                  : 'Short: the agents see it on the phone beside the price.'
              }
            />
            {/* With several coffees a grade has to say which one it belongs to;
                with one, that is stated below instead of asked. */}
            {onlyType ? null : (
              <SelectField
                field={form.field('coffee_type_id')}
                label="Coffee type"
                options={typeOptions}
                placeholder="Choose a coffee type…"
                hint="Arabica and Robusta are graded and priced separately, so a grade belongs to one of them."
              />
            )}
          </div>
          <p className="mt-4 text-sm text-muted">
            {`Applied to ${labelFor(COFFEE_FORMS, stage).toLowerCase()} at the ${labelFor(
              COFFEE_FORM_PLACES,
              stage,
            ).toLowerCase()}`}
            {onlyType ? `, for ${onlyType.name}` : ''}.
          </p>
        </Card>

        {failure ? <Banner kind="danger">{failure}</Banner> : null}

        <div className="flex gap-2">
          <Button type="submit" busy={form.submitting} disabled={activeTypes.length === 0}>
            Add grade
          </Button>
          <LinkButton href="/grades" variant="ghost">
            Cancel
          </LinkButton>
        </div>
      </form>
    </>
  );
}
