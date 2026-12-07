'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';

import { FarmerFields, FARMER_SERVER_FIELDS, type FarmerValues } from '@/components/farmer-fields';
import { Guard } from '@/components/guards';
import { Button, LinkButton } from '@/components/ui/button';
import { TextField } from '@/components/ui/fields';
import { Banner, Card, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import {
  blocksRegistration,
  describeReasons,
  eudrNote,
  hasPlot,
  similarityPercent,
} from '@/lib/farmers';
import { maxLength, pattern, required, useForm } from '@/lib/form';
import type { DuplicateCandidate, Facility, Farmer, FarmerGroup } from '@/lib/models';
import { ApiError, errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';

export default function FarmerNewPage() {
  return (
    <Guard permissions={['farmer.create']}>
      <FarmerNew />
    </Guard>
  );
}

type Values = FarmerValues & {
  plot_name: string;
  plot_area: string;
  plot_trees: string;
  plot_varieties: string;
};

/** Waits for the sites and groups, so the form opens with them to choose from. */
function FarmerNew() {
  const sites = useResource<Facility[]>(() => api.all<Facility>('/facilities'), [], []);
  const groups = useResource<FarmerGroup[]>(() => api.items<FarmerGroup>('/farmer-groups'), [], []);

  if (sites.isLoading || groups.isLoading) return <Loading label="Preparing the form…" />;
  return <FarmerForm sites={sites.value} groups={groups.value} />;
}

/**
 * Registering a farmer.
 *
 * The duplicate check is the part that matters. Deliveries, payments and the
 * end-of-season top-up all hang off the farmer id, so one person recorded twice
 * has their harvest split across two records and is paid wrongly for both. The
 * API will not let a national ID be reused at all; for a resemblance — a very
 * similar name, the same phone, a similar name in the same village — it asks
 * the registrar, because only someone who can look at the person knows.
 *
 * So saving happens in two passes: check, show what was found, and save only
 * once the registrar has said it is a different person. The first plot is
 * optional and goes in a second request, since the API records plots per
 * farmer.
 */
function FarmerForm({ sites, groups }: { sites: Facility[]; groups: FarmerGroup[] }) {
  const router = useRouter();
  const [failure, setFailure] = useState('');
  /** What the check found, or null before it has run. */
  const [candidates, setCandidates] = useState<DuplicateCandidate[] | null>(null);
  /** The registrar has looked at the candidates and says this is someone else. */
  const [confirmed, setConfirmed] = useState(false);
  const [plotWarning, setPlotWarning] = useState('');

  const blocked = candidates !== null && blocksRegistration(candidates);
  const needsConfirming = candidates !== null && candidates.length > 0 && !blocked && !confirmed;

  const form = useForm<Values>({
    initial: {
      full_name: '',
      gender: 'unspecified',
      year_of_birth: '',
      phone: '',
      national_id: '',
      home_facility_id:
        sites.filter((f) => f.type === 'collection_site').length === 1
          ? (sites.find((f) => f.type === 'collection_site')?.id ?? '')
          : '',
      group_id: '',
      province: '',
      district: '',
      sector: '',
      cell: '',
      village: '',
      membership_status: 'member',
      membership_date: '',
      payout_method: 'cash',
      payout_account: '',
      plot_name: '',
      plot_area: '',
      plot_trees: '',
      plot_varieties: '',
    },
    rules: {
      full_name: [required('What is the farmer called?'), maxLength(200)],
      home_facility_id: [required('Which site do they deliver to?')],
      year_of_birth: [pattern(/^(19|20)\d{2}$/, 'A year, like 1978.')],
      phone: [maxLength(32)],
      national_id: [maxLength(40)],
      payout_account: [maxLength(64)],
      plot_name: [maxLength(120)],
      plot_area: [pattern(/^\d{1,8}(\.\d{1,4})?$/, 'A number of hectares, like 1.5.')],
      plot_trees: [pattern(/^\d{1,8}$/, 'A whole number of trees.')],
    },
    onSubmit: async (v) => {
      setFailure('');
      setPlotWarning('');

      // Pass one: ask the API who this might already be. Only the answer the
      // registrar has seen counts, so a fresh check resets a previous
      // confirmation.
      if (candidates === null) {
        try {
          const found = await api.post<{ candidates: DuplicateCandidate[] }>(
            '/farmers/duplicate-check',
            {
              full_name: v.full_name.trim(),
              ...(v.phone.trim() ? { phone: v.phone.trim() } : {}),
              ...(v.national_id.trim() ? { national_id: v.national_id.trim() } : {}),
              ...(v.village.trim() ? { village: v.village.trim() } : {}),
            },
          );
          const list = found.candidates ?? [];
          setCandidates(list);
          setConfirmed(false);
          // Nothing found: fall straight through to the save rather than
          // making the registrar press the button twice for no reason.
          if (list.length > 0) return;
        } catch (e) {
          // A failed check must not become a silent save: the whole point is
          // that nobody is registered twice.
          setFailure(`Could not check for duplicates, so nothing was saved: ${errorMessage(e)}`);
          return;
        }
      }

      if (blocked) {
        setFailure('This national ID already belongs to a registered farmer.');
        return;
      }
      if (needsConfirming) {
        setFailure('Look at the possible matches and confirm this is a different person.');
        return;
      }

      const year = v.year_of_birth.trim() ? Number(v.year_of_birth) : undefined;
      let farmer: Farmer;
      try {
        farmer = await api.post<Farmer>('/farmers', {
          full_name: v.full_name.trim(),
          gender: v.gender,
          ...(year ? { year_of_birth: year } : {}),
          phone: v.phone.trim(),
          national_id: v.national_id.trim(),
          home_facility_id: v.home_facility_id,
          ...(v.group_id ? { group_id: v.group_id } : {}),
          province: v.province.trim(),
          district: v.district.trim(),
          sector: v.sector.trim(),
          cell: v.cell.trim(),
          village: v.village.trim(),
          membership_status: v.membership_status,
          ...(v.membership_date.trim() ? { membership_date: v.membership_date } : {}),
          payout_method: v.payout_method,
          payout_account: v.payout_account.trim(),
          // Only ever true once the registrar has seen the candidates and said
          // they are a different person. It never overrides a national ID.
          ...(confirmed ? { allow_duplicate: true } : {}),
        });
      } catch (e) {
        if (e instanceof ApiError && e.fields.length) {
          return e.fields.map((fe) => ({
            kind: 'server',
            message: fe.message,
            field: FARMER_SERVER_FIELDS[fe.field] ?? ('full_name' as const),
          }));
        }
        setFailure(errorMessage(e));
        return;
      }

      // The plot is a second request, so a failure here loses the plot and not
      // the farmer — who is registered and usable either way.
      if (hasPlot(v.plot_name)) {
        try {
          const farm = await api.post<{ eudr_status: string }>(`/farmers/${farmer.id}/farms`, {
            name: v.plot_name.trim(),
            ...(v.plot_area.trim() ? { area_hectares: v.plot_area.trim() } : {}),
            ...(v.plot_trees.trim() ? { tree_count: Number(v.plot_trees) } : {}),
            ...(v.plot_varieties.trim()
              ? {
                  varieties: v.plot_varieties
                    .split(',')
                    .map((x) => x.trim())
                    .filter(Boolean),
                }
              : {}),
          });
          const note = eudrNote(farm.eudr_status);
          if (note) setPlotWarning(note);
        } catch (e) {
          setFailure(
            `${farmer.full_name} was registered, but the plot was not saved: ${errorMessage(e)}. Add it from their record.`,
          );
          return;
        }
      }

      router.push('/farmers');
      return;
    },
  });

  return (
    <>
      <PageHeader
        title="Register a farmer"
        subtitle="Checked against the farmers already registered before saving, because one person recorded twice is paid wrongly for both halves of their harvest."
      />

      <form onSubmit={form.submit} className="flex max-w-2xl flex-col gap-5" noValidate>
        <FarmerFields
          form={form}
          sites={sites}
          groups={groups}
          nationalIdHint="Stored encrypted and never shown again in full. It is the one thing that proves two records are the same person."
        />

        <Card heading="First plot">
          <p className="mb-4 text-sm text-muted">
            Optional, and more can be added later. A plot needs a name; the rest can be filled in
            when someone visits it.
          </p>
          <div className="grid gap-4 sm:grid-cols-2">
            <TextField field={form.field('plot_name')} label="Plot name" placeholder="Hill plot" />
            <TextField
              field={form.field('plot_trees')}
              label="Number of trees"
              inputMode="numeric"
              placeholder="2400"
              hint="Roughly how many coffee trees are on this plot."
            />
            <TextField
              field={form.field('plot_area')}
              label="Area (hectares)"
              inputMode="decimal"
              placeholder="1.5"
              hint="Plots of 4 hectares or more need a mapped boundary for EUDR."
            />
            <TextField
              field={form.field('plot_varieties')}
              label="Varieties"
              placeholder="Bourbon, Jackson"
              hint="Separated by commas."
            />
          </div>
        </Card>

        {candidates !== null && candidates.length > 0 ? (
          <Card heading={blocked ? 'Already registered' : 'Possible matches'}>
            <p className="mb-3 text-sm text-muted">
              {blocked
                ? 'A farmer with this national ID is already registered. Open their record instead of making a second one — or correct the ID if it was mistyped.'
                : 'These farmers resemble the one being registered. Look at them before saving: if one of them is this person, open their record instead.'}
            </p>
            <Table caption="Possible duplicates">
              <thead>
                <tr>
                  <th scope="col" className={TH}>
                    Farmer
                  </th>
                  <th scope="col" className={TH}>
                    Village
                  </th>
                  <th scope="col" className={TH}>
                    Why
                  </th>
                  <th scope="col" className={TH}>
                    Name match
                  </th>
                </tr>
              </thead>
              <tbody>
                {candidates.map((c) => (
                  <tr key={c.farmer_id}>
                    <th scope="row" className={`${TD} font-semibold text-ink`}>
                      {c.full_name}
                      <span className="block font-mono text-xs font-normal text-muted">
                        {c.farmer_number}
                      </span>
                    </th>
                    <td className={TD}>{c.village ?? '—'}</td>
                    <td className={TD}>
                      <Tag kind={blocksRegistration([c]) ? 'danger' : 'warn'}>
                        {describeReasons(c)}
                      </Tag>
                    </td>
                    <td className={TD}>{similarityPercent(c)}%</td>
                  </tr>
                ))}
              </tbody>
            </Table>

            {blocked ? null : (
              <label className="mt-4 flex cursor-pointer items-start gap-3 rounded-field border border-line px-3 py-2.5">
                <input
                  type="checkbox"
                  className="mt-1 size-4 accent-brand"
                  checked={confirmed}
                  onChange={(e) => setConfirmed(e.target.checked)}
                />
                <span className="text-sm text-ink">
                  I have looked at these and this is a <strong>different person</strong>.
                </span>
              </label>
            )}
          </Card>
        ) : null}

        {plotWarning ? <Banner kind="warn">{plotWarning}</Banner> : null}
        {failure ? <Banner kind="danger">{failure}</Banner> : null}

        <div className="flex flex-wrap items-center gap-3">
          <Button type="submit" busy={form.submitting} disabled={blocked || needsConfirming}>
            {candidates === null ? 'Check and register' : 'Register farmer'}
          </Button>
          <LinkButton href="/farmers" variant="ghost">
            Cancel
          </LinkButton>
          {candidates !== null ? (
            <Button
              variant="ghost"
              size="sm"
              onPress={() => {
                // Details changed after a check: the old answer no longer
                // describes what is about to be saved.
                setCandidates(null);
                setConfirmed(false);
                setFailure('');
              }}
            >
              Check again
            </Button>
          ) : null}
        </div>
      </form>
    </>
  );
}
