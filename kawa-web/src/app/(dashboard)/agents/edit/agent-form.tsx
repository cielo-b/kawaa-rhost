'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';

import { ResetPasswordModal } from '@/components/reset-password-modal';
import { Button, LinkButton } from '@/components/ui/button';
import { SelectField, TextField } from '@/components/ui/fields';
import { Banner, Card, PageHeader } from '@/components/ui/layout';
import { SitePicker } from '@/components/ui/site-picker';
import { api } from '@/lib/api';
import { email, maxLength, pattern, required, useForm } from '@/lib/form';
import { EMPLOYMENT_TYPES, PAYOUT_METHODS, type Agent, type Facility } from '@/lib/models';
import { AMOUNT_PATTERN, editableAmount } from '@/lib/money';
import { changedDetails, detailsOf } from '@/lib/people';
import { ApiError, errorMessage } from '@/lib/problem';
import { useSession } from '@/lib/session';

type Values = {
  full_name: string;
  phone: string;
  email: string;
  employment_type: string;
  commission_per_kg: string;
  payout_method: string;
  payout_account: string;
  notes: string;
  status: string;
};

const SERVER_FIELDS = new Set<string>([
  'full_name',
  'phone',
  'email',
  'employment_type',
  'commission_per_kg',
  'payout_method',
  'payout_account',
  'notes',
  'status',
]);

const STATUSES = [
  { value: 'active', label: 'Active' },
  { value: 'inactive', label: 'Inactive (ends every site assignment)' },
];

const currentAssignments = (agent: Agent) => agent.assignments.filter((x) => !x.ended_at);
const siteIds = (agent: Agent) => currentAssignments(agent).map((x) => x.facility_id);
const stationIds = (agent: Agent) => agent.delivery_stations.map((s) => s.facility_id);
const sameSet = (a: string[], b: string[]) =>
  a.length === b.length && a.every((x) => b.includes(x));

/**
 * Edits a field agent with the same sections as the Add agent screen.
 *
 * The API keeps these apart, so saving is several requests: the person's details, the agent profile,
 * each site added or ended, and the delivery stations. Only what changed is sent. What each request
 * saved is remembered, so saving again after a failure sends only what is left.
 *
 * The commission rate needs nobody's approval, unlike a coffee price. Changing it is not
 * retrospective: every delivery has already accrued its commission at the rate that was in force when
 * it was recorded.
 */
export function AgentForm({ agent, facilities }: { agent: Agent; facilities: Facility[] }) {
  const router = useRouter();
  const session = useSession();
  // The name and sign-in belong to the person's account, which has a permission of its own.
  const canEditPerson = session.canOrgWide('member.manage');

  const [saved, setSaved] = useState(agent);
  const [savedDetails, setSavedDetails] = useState(() => detailsOf(agent));
  const [sites, setSites] = useState(() => siteIds(agent));
  const [stations, setStations] = useState(() => stationIds(agent));
  const [sitesProblem, setSitesProblem] = useState('');
  const [failure, setFailure] = useState('');
  const [resetting, setResetting] = useState(false);
  const [passwordSet, setPasswordSet] = useState(false);

  // A site or station held since before it closed is still listed, so it can be unticked.
  const offered = (type: Facility['type'], held: string[]) =>
    facilities.filter((f) => (f.type === type && f.status === 'active') || held.includes(f.id));

  const form = useForm<Values>({
    initial: {
      ...detailsOf(agent),
      employment_type: agent.employment_type,
      // "20.00" reads as "20" in a field somebody has to retype.
      commission_per_kg: editableAmount(agent.commission_per_kg, 'RWF'),
      payout_method: agent.payout_method,
      payout_account: agent.payout_account ?? '',
      notes: agent.notes ?? '',
      status: agent.status,
    },
    rules: {
      full_name: [required("Enter the agent's full name.")],
      email: [email('That does not look like an email address.')],
      employment_type: [required()],
      commission_per_kg: [
        pattern(AMOUNT_PATTERN, 'An amount per kilo, like 20 — digits, and at most two decimals.'),
      ],
      payout_account: [maxLength(64)],
      notes: [maxLength(1000)],
      status: [required()],
    },
    onSubmit: async (v) => {
      setFailure('');
      setSitesProblem('');
      if (canEditPerson && !v.phone.trim() && !v.email.trim()) {
        return {
          kind: 'required',
          message: 'Keep a phone number or an email, or they could never sign in again.',
          field: 'phone' as const,
        };
      }
      const active = v.status === 'active';
      const reactivating = active && saved.status !== 'active';
      if (active && sites.length === 0 && (reactivating || siteIds(saved).length > 0)) {
        setSitesProblem('Choose at least one site.');
        return;
      }

      const done: string[] = [];
      let step = 'The person’s details';
      try {
        const details = { full_name: v.full_name, phone: v.phone, email: v.email };
        const changes = changedDetails(savedDetails, details);
        if (canEditPerson && Object.keys(changes).length > 0) {
          await api.patch(`/members/${saved.member_id}/details`, changes);
          setSavedDetails(details);
          done.push(step);
        }

        // Before the sites: the API gives sites and stations to an active agent only.
        step = 'The engagement and payout';
        let latest = await api.patch<Agent>(`/agents/${saved.id}`, {
          employment_type: v.employment_type,
          // Empty means no commission, which the API stores as 0.
          commission_per_kg: v.commission_per_kg.trim() || '0',
          payout_method: v.payout_method,
          payout_account: v.payout_account.trim(),
          notes: v.notes.trim(),
          status: v.status,
        });
        setSaved(latest);
        done.push(step);

        if (active) {
          step = 'The sites';
          // New sites first, so a move never leaves them with none.
          for (const facility_id of sites.filter((x) => !siteIds(latest).includes(x))) {
            latest = await api.post<Agent>(`/agents/${saved.id}/assignments`, { facility_id });
            setSaved(latest);
          }
          for (const a of currentAssignments(latest).filter(
            (x) => !sites.includes(x.facility_id),
          )) {
            latest = await api.post<Agent>(`/agents/${saved.id}/assignments/${a.id}/end`);
            setSaved(latest);
          }
          done.push(step);

          step = 'The delivery stations';
          if (!sameSet(stations, stationIds(latest))) {
            latest = await api.put<Agent>(`/agents/${saved.id}/delivery-stations`, {
              facility_ids: stations,
            });
            setSaved(latest);
          }
        }
        router.push('/agents');
        return;
      } catch (e) {
        const before = done.length ? ` Already saved: ${done.join(', ').toLowerCase()}.` : '';
        const fields = e instanceof ApiError ? e.fields : [];
        const mapped = fields.filter((fe) => SERVER_FIELDS.has(fe.field));
        const unmapped = fields.filter((fe) => !SERVER_FIELDS.has(fe.field));
        const reason = unmapped.length
          ? unmapped.map((fe) => `${fe.field}: ${fe.message}`).join('; ')
          : mapped.length
            ? 'Check the marked fields.'
            : errorMessage(e);
        setFailure(`${step} could not be saved. ${reason}${before}`);
        return mapped.map((fe) => ({
          kind: 'server',
          message: fe.message,
          field: fe.field as keyof Values,
        }));
      }
    },
  });

  const active = form.values.status === 'active';

  return (
    <>
      <PageHeader title={agent.full_name} subtitle={`Agent ${agent.agent_code}`} />

      <form onSubmit={form.submit} className="flex max-w-2xl flex-col gap-5" noValidate>
        <Card heading="Person">
          <p className="mb-4 text-sm text-muted">
            {canEditPerson
              ? 'Their name and sign-in details belong to the person, so a change follows them into any other organization they work in.'
              : 'You need permission to manage users to change their name, sign-in details or password.'}
          </p>
          <div className="grid gap-4 sm:grid-cols-2">
            <TextField
              field={form.field('full_name')}
              label="Full name"
              disabled={!canEditPerson}
            />
            <TextField
              field={form.field('phone')}
              label="Phone number"
              type="tel"
              disabled={!canEditPerson}
            />
            <TextField
              field={form.field('email')}
              label="Email"
              type="email"
              disabled={!canEditPerson}
            />
          </div>
          {canEditPerson ? (
            <div className="mt-4 flex flex-col items-start gap-3">
              <Button variant="secondary" size="sm" onPress={() => setResetting(true)}>
                Reset password
              </Button>
              {passwordSet ? (
                <Banner kind="ok">New password set. Give it to them yourself.</Banner>
              ) : null}
            </div>
          ) : null}
        </Card>

        {active ? (
          <>
            <Card heading="Sites">
              <SitePicker
                sites={offered('collection_site', siteIds(saved))}
                selected={sites}
                onChange={setSites}
                label="Where they collect coffee"
                hint="Their app downloads the farmers, prices and open session of these sites. At least one is needed."
                problem={sitesProblem}
              />
            </Card>

            <Card heading="Delivery stations">
              <SitePicker
                sites={offered('washing_station', stationIds(saved))}
                selected={stations}
                onChange={setStations}
                label="Where they deliver cherry"
                hint="They may send coffee to the stations ticked here only. Tick none to allow any station."
              />
            </Card>
          </>
        ) : (
          <Banner kind="warn">
            An inactive agent works at no site. Set the status to Active to choose sites and
            delivery stations.
          </Banner>
        )}

        <Card heading="Engagement and payout">
          <p className="mb-4 text-sm text-muted">
            A new rate applies to the coffee bought from now on. Commission already earned keeps the
            rate it was recorded at.
          </p>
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
              hint="Leave empty for no commission. The agent sees it in their app."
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
            <SelectField field={form.field('status')} label="Status" options={STATUSES} />
          </div>
        </Card>

        {failure ? <Banner kind="danger">{failure}</Banner> : null}

        <div className="flex gap-2">
          <Button type="submit" busy={form.submitting}>
            Save changes
          </Button>
          <LinkButton href="/agents" variant="ghost">
            Cancel
          </LinkButton>
        </div>
      </form>

      {/* Outside the form above: the modal has a form of its own. */}
      {resetting ? (
        <ResetPasswordModal
          member={{ id: saved.member_id, full_name: saved.full_name }}
          onClose={() => setResetting(false)}
          onDone={() => {
            setResetting(false);
            setPasswordSet(true);
          }}
        />
      ) : null}
    </>
  );
}
