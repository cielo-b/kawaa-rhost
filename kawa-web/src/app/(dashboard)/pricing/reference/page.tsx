'use client';

import { useState } from 'react';

import { Guard } from '@/components/guards';
import { Button, LinkButton } from '@/components/ui/button';
import { SelectField, TextField } from '@/components/ui/fields';
import { Banner, Card, Empty, Loading, PageHeader } from '@/components/ui/layout';
import { SeasonPicker } from '@/components/ui/season-picker';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { toRfc3339 } from '@/lib/datetime';
import { maxLength, pattern, required, useForm } from '@/lib/form';
import { COFFEE_FORMS, labelFor, type CoffeeForm, type ReferencePrice } from '@/lib/models';
import { AMOUNT_PATTERN, formatPrice } from '@/lib/money';
import { ApiError, errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';
import { useSeasonChoice, withSeason } from '@/lib/use-season';

export default function ReferencePricesPage() {
  return (
    <Guard permissions={['pricing.view']}>
      <ReferencePrices />
    </Guard>
  );
}

/**
 * The regulator's floor prices for the season.
 *
 * In Rwanda NAEB sets a minimum price per kilo of cherry, and a cooperative
 * paying less than that is in breach. Recording it here is what lets the API
 * flag a proposed price as `below_reference` and make approving it a deliberate
 * act rather than an oversight — so this screen is the one that gives the
 * approval queue its teeth.
 *
 * A floor is set per coffee *form*, not per grade: the regulator prices cherry,
 * and the cooperative decides what grade A cherry is worth above that.
 */
function ReferencePrices() {
  const user = useSession();
  // Recording a floor price is RequireOrgWide("pricing.create") at the API, so
  // a site-scoped grant is not enough to be offered the form.
  const canRecord = user.canOrgWide('pricing.create');
  const seasons = useSeasonChoice();
  const seasonId = seasons.selected?.id ?? null;
  const currency = seasons.selected?.currency ?? '';

  const references = useResource<ReferencePrice[]>(
    () =>
      seasonId
        ? api.items<ReferencePrice>(`/sessions/${seasonId}/reference-prices`)
        : Promise.resolve([]),
    [],
    [seasonId],
  );

  /** The floor in force per form: the API sends the newest first. */
  const inForce = new Map<CoffeeForm, ReferencePrice>();
  for (const r of references.value) {
    if (!inForce.has(r.coffee_form)) inForce.set(r.coffee_form, r);
  }

  return (
    <>
      <PageHeader
        title="Floor prices"
        subtitle="The regulator's minimum per kilo. A proposed price below it can only be approved deliberately."
      >
        {seasonId ? (
          <LinkButton href={withSeason('/pricing', seasonId)} variant="ghost">
            Back to prices
          </LinkButton>
        ) : null}
      </PageHeader>

      {seasons.isLoading ? (
        <Loading label="Loading seasons…" />
      ) : seasons.error ? (
        <Banner kind="danger">{errorMessage(seasons.error)}</Banner>
      ) : !seasons.selected ? (
        <Empty title="No season" hint="A floor price is recorded against a buying season.">
          <LinkButton href="/seasons" variant="secondary">
            Seasons
          </LinkButton>
        </Empty>
      ) : (
        <div className="flex flex-col gap-5">
          <Card>
            <SeasonPicker
              seasons={seasons.seasons}
              selectedId={seasonId}
              onSelect={seasons.select}
            />
          </Card>

          <Card heading="In force now">
            {references.isLoading ? (
              <Loading label="Loading floor prices…" />
            ) : references.error ? (
              <Banner kind="danger">{errorMessage(references.error)}</Banner>
            ) : inForce.size === 0 ? (
              <p className="text-sm text-muted">
                No floor price is recorded for this season, so no proposed price will be flagged as
                below it. Record the regulator&rsquo;s price below.
              </p>
            ) : (
              <dl className="grid gap-4 sm:grid-cols-2">
                {COFFEE_FORMS.filter((f) => inForce.has(f.value)).map((f) => {
                  const r = inForce.get(f.value);
                  if (!r) return null;
                  return (
                    <div key={f.value} className="rounded-field border border-line px-4 py-3">
                      <dt className="text-sm font-semibold text-ink">{f.label}</dt>
                      <dd className="mt-1 text-xl font-extrabold text-ink">
                        {formatPrice(r.price_per_kg, currency)}
                        <span className="ml-1 text-sm font-semibold text-muted">{currency}/kg</span>
                      </dd>
                      <dd className="mt-1 text-xs text-muted">
                        {r.source} · from {new Date(r.effective_from).toLocaleDateString()}
                      </dd>
                    </div>
                  );
                })}
              </dl>
            )}
          </Card>

          {seasonId && canRecord ? (
            <AddReference seasonId={seasonId} currency={currency} onAdded={references.reload} />
          ) : null}

          {references.value.length > 0 ? (
            <Card heading="Everything recorded" padded={false}>
              <Table caption="Floor prices recorded for this season">
                <thead>
                  <tr>
                    <th scope="col" className={TH}>
                      Coffee
                    </th>
                    <th scope="col" className={TH}>
                      Floor / kg
                    </th>
                    <th scope="col" className={TH}>
                      Source
                    </th>
                    <th scope="col" className={TH}>
                      In force from
                    </th>
                    <th scope="col" className={TH}>
                      Note
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {references.value.map((r) => (
                    <tr key={r.id}>
                      <th scope="row" className={`${TD} font-semibold text-ink`}>
                        {labelFor(COFFEE_FORMS, r.coffee_form)}
                      </th>
                      <td className={TD}>{formatPrice(r.price_per_kg, currency)}</td>
                      <td className={TD}>{r.source}</td>
                      <td className={`${TD} text-xs text-muted`}>
                        {new Date(r.effective_from).toLocaleString()}
                      </td>
                      <td className={TD}>{r.notes ?? '—'}</td>
                    </tr>
                  ))}
                </tbody>
              </Table>
            </Card>
          ) : null}
        </div>
      )}
    </>
  );
}

const INITIAL = {
  coffee_form: 'cherry' as CoffeeForm,
  price_per_kg: '',
  source: 'NAEB',
  effective_from: '',
  notes: '',
};

type Values = typeof INITIAL;

const SERVER_FIELDS: Record<string, keyof Values> = {
  coffee_form: 'coffee_form',
  price_per_kg: 'price_per_kg',
  source: 'source',
  effective_from: 'effective_from',
  notes: 'notes',
};

/**
 * Recording a floor price. Each one is a new row rather than an edit: the
 * regulator can raise the floor mid-season, and a price approved under the old
 * floor was not in breach at the time, so the history has to stay.
 */
function AddReference({
  seasonId,
  currency,
  onAdded,
}: {
  seasonId: string;
  currency: string;
  onAdded: () => void;
}) {
  const [failure, setFailure] = useState('');

  const form = useForm<Values>({
    initial: INITIAL,
    rules: {
      coffee_form: [required()],
      price_per_kg: [
        required('What is the floor price?'),
        pattern(AMOUNT_PATTERN, 'Digits and at most two decimals, like 600 or 600.50.'),
      ],
      source: [maxLength(100)],
      notes: [maxLength(500)],
    },
    onSubmit: async (v) => {
      setFailure('');
      // An unparseable date throws on the way to RFC 3339, which inside a
      // submit handler means the form silently does nothing.
      let effectiveFrom: string | undefined;
      if (v.effective_from.trim() !== '') {
        const rfc = toRfc3339(v.effective_from);
        if (rfc === null) {
          return {
            kind: 'invalid',
            message: 'That is not a date and time. Use something like 2026-03-01T08:00.',
            field: 'effective_from' as const,
          };
        }
        effectiveFrom = rfc;
      }
      try {
        await api.post<ReferencePrice>(`/sessions/${seasonId}/reference-prices`, {
          coffee_form: v.coffee_form,
          price_per_kg: v.price_per_kg.trim(),
          ...(v.source.trim() ? { source: v.source.trim() } : {}),
          ...(effectiveFrom ? { effective_from: effectiveFrom } : {}),
          ...(v.notes.trim() ? { notes: v.notes.trim() } : {}),
        });
        onAdded();
        return;
      } catch (e) {
        if (e instanceof ApiError && e.fields.length) {
          return e.fields.map((fe) => ({
            kind: 'server',
            message: fe.message,
            field: SERVER_FIELDS[fe.field] ?? ('price_per_kg' as const),
          }));
        }
        setFailure(errorMessage(e));
        return;
      }
    },
  });

  return (
    <Card heading="Record a floor price">
      <form onSubmit={form.submit} className="flex flex-col gap-4" noValidate>
        <div className="grid gap-4 sm:grid-cols-2">
          <SelectField
            field={form.field('coffee_form')}
            label="Coffee"
            options={COFFEE_FORMS}
            hint="The regulator prices the form, not the grade."
          />
          <TextField
            field={form.field('price_per_kg')}
            label={`Floor price per kg${currency ? ` (${currency})` : ''}`}
            inputMode="decimal"
            placeholder="600"
          />
          <TextField
            field={form.field('source')}
            label="Who set it"
            placeholder="NAEB"
            hint="The authority this came from."
          />
          <TextField
            field={form.field('effective_from')}
            label="In force from"
            type="datetime-local"
            hint="Leave empty for now."
          />
          <TextField
            field={form.field('notes')}
            label="Note"
            placeholder="Published in the NAEB circular of…"
          />
        </div>
        {failure ? <Banner kind="danger">{failure}</Banner> : null}
        <div>
          <Button type="submit" variant="secondary" busy={form.submitting}>
            Record floor price
          </Button>
        </div>
      </form>
    </Card>
  );
}
