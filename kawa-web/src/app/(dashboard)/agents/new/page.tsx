'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';

import { Guard } from '@/components/guards';
import { Button, LinkButton } from '@/components/ui/button';
import { SelectField, TextField } from '@/components/ui/fields';
import { Banner, Card, Loading, PageHeader } from '@/components/ui/layout';
import { SitePicker } from '@/components/ui/site-picker';
import { api } from '@/lib/api';
import { email, minLength, pattern, required, useForm } from '@/lib/form';
import { EMPLOYMENT_TYPES, PAYOUT_METHODS, type Agent, type Facility } from '@/lib/models';
import { AMOUNT_PATTERN } from '@/lib/money';
import { ApiError, errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';

export default function AgentNewPage() {
  return (
    <Guard permissions={['agent.manage']}>
      <AgentNew />
    </Guard>
  );
}

const INITIAL = {
  full_name: '',
  phone: '',
  email: '',
  password: '',
  employment_type: 'employee',
  commission_per_kg: '',
  payout_method: 'cash',
  payout_account: '',
  notes: '',
};

type Values = typeof INITIAL;

/** The API nests the login under `user`, which this form keeps flat. */
const SERVER_FIELDS: Record<string, keyof Values> = {
  'user.full_name': 'full_name',
  'user.phone': 'phone',
  'user.email': 'email',
  'user.password': 'password',
  employment_type: 'employment_type',
  commission_per_kg: 'commission_per_kg',
  payout_method: 'payout_method',
  payout_account: 'payout_account',
  notes: 'notes',
};

/**
 * Registers a field agent and the login they will use in the Kawaa app.
 *
 * The API can also attach an agent profile to an existing member (member_id);
 * this form always creates or links a login, which is the common case.
 */
function AgentNew() {
  const router = useRouter();

  const [failure, setFailure] = useState('');
  const [sitesProblem, setSitesProblem] = useState('');
  const [sites, setSites] = useState<string[]>([]);
  const [stations, setStations] = useState<string[]>([]);

  const facilities = useResource<Facility[]>(() => api.all<Facility>('/facilities'), [], []);

  /** Agents buy coffee at collection sites, so only those are offered. */
  const collectionSites = facilities.value.filter(
    (f) => f.type === 'collection_site' && f.status === 'active',
  );

  const washingStations = facilities.value.filter(
    (f) => f.type === 'washing_station' && f.status === 'active',
  );

  const form = useForm<Values>({
    initial: INITIAL,
    rules: {
      full_name: [required("Enter the agent's full name.")],
      password: [minLength(8, 'Use at least 8 characters.')],
      email: [email('That does not look like an email address.')],
      commission_per_kg: [
        pattern(AMOUNT_PATTERN, 'An amount per kilo, like 20 — digits, and at most two decimals.'),
      ],
    },
    onSubmit: async (v) => {
      setFailure('');
      setSitesProblem('');
      if (!v.phone.trim() && !v.email.trim()) {
        return {
          kind: 'required',
          message: 'Give a phone number or an email so they can sign in.',
          field: 'phone' as const,
        };
      }
      if (sites.length === 0) {
        setSitesProblem('Choose at least one site.');
        return;
      }
      try {
        await api.post<Agent>('/agents', {
          user: {
            full_name: v.full_name.trim(),
            ...(v.phone.trim() ? { phone: v.phone.trim() } : {}),
            ...(v.email.trim() ? { email: v.email.trim() } : {}),
            ...(v.password ? { password: v.password } : {}),
          },
          facility_ids: sites,
          ...(stations.length ? { delivery_station_ids: stations } : {}),
          employment_type: v.employment_type,
          ...(v.commission_per_kg.trim() ? { commission_per_kg: v.commission_per_kg.trim() } : {}),
          payout_method: v.payout_method,
          ...(v.payout_account.trim() ? { payout_account: v.payout_account.trim() } : {}),
          ...(v.notes.trim() ? { notes: v.notes.trim() } : {}),
        });
        router.push('/agents');
        return;
      } catch (e) {
        if (e instanceof ApiError && e.fields.length) {
          const unmapped = e.fields.filter((fe) => !SERVER_FIELDS[fe.field]);
          if (unmapped.length) {
            setSitesProblem(unmapped.map((fe) => `${fe.field}: ${fe.message}`).join('\n'));
          }
          return e.fields
            .filter((fe) => SERVER_FIELDS[fe.field])
            .map((fe) => ({
              kind: 'server',
              message: fe.message,
              field: SERVER_FIELDS[fe.field]!,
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
        title="Add field agent"
        subtitle="They will sign in to the Kawaa app on their phone with these details."
      />

      <form onSubmit={form.submit} className="flex max-w-2xl flex-col gap-5" noValidate>
        <Card heading="Person">
          <p className="mb-4 text-sm text-muted">
            Agents normally sign in with a phone number. If they already have a Kawaa account, it is
            linked rather than created again.
          </p>
          <div className="grid gap-4 sm:grid-cols-2">
            <TextField
              field={form.field('full_name')}
              label="Full name"
              placeholder="Eric Nsengimana"
            />
            <TextField
              field={form.field('phone')}
              label="Phone number"
              type="tel"
              placeholder="0788123456"
            />
            <TextField field={form.field('email')} label="Email" type="email" />
            <TextField
              field={form.field('password')}
              label="Temporary password"
              type="password"
              hint="At least 8 characters. They use it the first time they sign in to the app."
            />
          </div>
        </Card>

        <Card heading="Sites">
          {facilities.isLoading ? (
            <Loading label="Loading sites…" />
          ) : (
            <SitePicker
              sites={collectionSites}
              selected={sites}
              onChange={setSites}
              label="Where they collect coffee"
              hint="Their app downloads the farmers, prices and open session of these sites. At least one is needed."
              problem={sitesProblem}
            />
          )}
        </Card>

        <Card heading="Delivery stations">
          {facilities.isLoading ? (
            <Loading label="Loading stations…" />
          ) : (
            <SitePicker
              sites={washingStations}
              selected={stations}
              onChange={setStations}
              label="Where they deliver cherry"
              hint="They may send coffee to the stations ticked here only. Tick none to allow any station."
            />
          )}
        </Card>

        <Card heading="Engagement and payout">
          <div className="grid gap-4 sm:grid-cols-2">
            <SelectField
              field={form.field('employment_type')}
              label="Engagement"
              options={EMPLOYMENT_TYPES}
            />
            <TextField
              field={form.field('commission_per_kg')}
              label="Commission per kilo"
              placeholder="20"
              hint="What they earn on every kilo they buy. Leave empty for none; it can be set later."
            />
            <SelectField
              field={form.field('payout_method')}
              label="How they are paid"
              options={PAYOUT_METHODS}
            />
            <TextField
              field={form.field('payout_account')}
              label="Payout account"
              hint="Mobile money number or bank account, when they are not paid in cash."
            />
            <TextField field={form.field('notes')} label="Notes" />
          </div>
        </Card>

        {failure ? <Banner kind="danger">{failure}</Banner> : null}

        <div className="flex gap-2">
          <Button type="submit" busy={form.submitting}>
            Add agent
          </Button>
          <LinkButton href="/agents" variant="ghost">
            Cancel
          </LinkButton>
        </div>
      </form>
    </>
  );
}
