'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';

import { Guard } from '@/components/guards';
import { Button, LinkButton } from '@/components/ui/button';
import { TextField } from '@/components/ui/fields';
import { Banner, Card, Loading, PageHeader } from '@/components/ui/layout';
import { SitePicker } from '@/components/ui/site-picker';
import { api } from '@/lib/api';
import { plainDate } from '@/lib/datetime';
import { maxLength, pattern, required, useForm } from '@/lib/form';
import type { Facility, Session } from '@/lib/models';
import { ApiError, errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { suggestSeason, type SeasonSuggestion } from '@/lib/seasons';
import { useSession } from '@/lib/session';

export default function SeasonNewPage() {
  return (
    <Guard permissions={['session.create']}>
      <SeasonNew />
    </Guard>
  );
}

type Values = {
  code: string;
  name: string;
  currency: string;
  starts_on: string;
  ends_on: string;
  notes: string;
};

const SERVER_FIELDS: Record<string, keyof Values> = {
  code: 'code',
  name: 'name',
  currency: 'currency',
  starts_on: 'starts_on',
  ends_on: 'ends_on',
  notes: 'notes',
};

/**
 * Waits for the existing seasons before opening the form, so it can be filled
 * in with the next code and the usual harvest window rather than a blank.
 *
 * The form is a separate component because `useForm` takes its starting values
 * once, when it mounts: a suggestion that arrived afterwards would need an
 * effect to push into state, and deriving it before mounting is simpler and
 * cannot go stale.
 */
function SeasonNew() {
  const seasons = useResource<Session[]>(() => api.items<Session>('/sessions'), [], []);

  if (seasons.isLoading) return <Loading label="Preparing the form…" />;
  // A failed load is not fatal here: it only costs the suggestion, so the form
  // still opens, just empty.
  return <SeasonForm suggestion={suggestSeason(seasons.value, new Date())} />;
}

/**
 * A new season starts as a draft: it can be given sites and prices, and buys no
 * coffee until it is opened. That is deliberate — opening a season with no
 * approved prices would leave agents unable to record anything.
 */
function SeasonForm({ suggestion }: { suggestion: SeasonSuggestion }) {
  const router = useRouter();
  const session = useSession();
  const [failure, setFailure] = useState('');

  // Repeating, non-text input stays plain state rather than being bent into
  // the form hook.
  const [siteIds, setSiteIds] = useState<string[]>([]);

  const facilities = useResource<Facility[]>(() => api.all<Facility>('/facilities'), [], []);

  /**
   * Only active collection sites: the API refuses anything else, because a
   * washing station or a warehouse does not buy coffee from farmers.
   */
  const collectionSites = facilities.value.filter(
    (f) => f.type === 'collection_site' && f.status === 'active',
  );

  const form = useForm<Values>({
    initial: {
      code: suggestion.code,
      name: suggestion.name,
      currency: '',
      starts_on: suggestion.starts_on,
      ends_on: suggestion.ends_on,
      notes: '',
    },
    rules: {
      code: [required('Give the season a short code, like 2026/2027-A.'), maxLength(32)],
      name: [required('Give the season a name.'), maxLength(200)],
      currency: [
        pattern(/^[A-Za-z]{3}$/, 'Three letters, like RWF. Leave it empty to use the default.'),
      ],
      starts_on: [
        required('When does buying start?'),
        plainDate('Use a real date, like 2026-03-01.'),
      ],
      ends_on: [
        required('When is it expected to end?'),
        plainDate('Use a real date, like 2026-07-31.'),
      ],
      notes: [maxLength(2000)],
    },
    onSubmit: async (v) => {
      setFailure('');
      // The API checks this too, but saying it here points at the field.
      if (v.ends_on < v.starts_on) {
        return {
          kind: 'invalid',
          message: 'The season cannot end before it starts.',
          field: 'ends_on' as const,
        };
      }
      try {
        const created = await api.post<Session>('/sessions', {
          code: v.code.trim(),
          name: v.name.trim(),
          ...(v.currency.trim() ? { currency: v.currency.trim().toUpperCase() } : {}),
          starts_on: v.starts_on,
          ends_on: v.ends_on,
          ...(siteIds.length ? { facility_ids: siteIds } : {}),
          ...(v.notes.trim() ? { notes: v.notes.trim() } : {}),
        });
        // Straight to the season, because the next step — prices, then
        // opening it — is there.
        router.push(`/seasons/detail?id=${created.id}`);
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
      <PageHeader
        title="New season"
        subtitle="It starts as a draft: give it sites and prices first, then open it. No coffee can be bought until it is open."
      />

      <div className="mb-5 max-w-2xl">
        <Banner kind="info">
          Filled in with the next code and the usual harvest window. Change anything that does not
          match this season.
        </Banner>
      </div>

      <form onSubmit={form.submit} className="flex max-w-2xl flex-col gap-5" noValidate>
        <Card>
          <div className="grid gap-4 sm:grid-cols-2">
            <TextField field={form.field('name')} label="Name" placeholder="2026/2027 Season A" />
            <TextField
              field={form.field('code')}
              label="Short code"
              placeholder="2026/2027-A"
              hint="Short and unique: it identifies the season in reports and on the phones."
            />
            <TextField
              field={form.field('starts_on')}
              label="Starts on"
              type="date"
              max={form.values.ends_on || undefined}
              hint="The first day of buying."
            />
            <TextField
              field={form.field('ends_on')}
              label="Expected to end on"
              type="date"
              min={form.values.starts_on || undefined}
              hint="A plan, not a deadline: the season closes when you close it."
            />
            <TextField
              field={form.field('currency')}
              label="Currency"
              placeholder={session.activeOrganization ? 'RWF' : ''}
              hint="Three letters. Leave it empty to use the organization's own currency."
            />
          </div>
        </Card>

        <Card heading="Collection sites">
          <p className="mb-4 text-sm text-muted">
            Which sites buy coffee in this season. A site can be open in only one season at a time,
            and sites can be added later — but a site with no price for a grade cannot buy that
            grade at all.
          </p>
          {facilities.error ? (
            <Banner kind="danger">{errorMessage(facilities.error)}</Banner>
          ) : (
            <SitePicker
              sites={collectionSites}
              selected={siteIds}
              onChange={setSiteIds}
              label="Sites buying in this season"
              hint="Only active collection sites can buy from farmers."
            />
          )}
        </Card>

        <Card heading="Notes">
          <TextField
            field={form.field('notes')}
            label="Notes"
            placeholder="What this season covers, agreed with the board on…"
          />
        </Card>

        {failure ? <Banner kind="danger">{failure}</Banner> : null}

        <div className="flex gap-2">
          <Button type="submit" busy={form.submitting}>
            Create draft season
          </Button>
          <LinkButton href="/seasons" variant="ghost">
            Cancel
          </LinkButton>
        </div>
      </form>
    </>
  );
}
