'use client';

import Link from 'next/link';

import { DashboardPanels } from '@/components/dashboard-panels';
import { LinkButton } from '@/components/ui/button';
import { Banner, Card, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { api } from '@/lib/api';
import type { Agent, Facility, Member, Transporter } from '@/lib/models';
import { panelsFor } from '@/lib/dashboard';
import { roleSummary } from '@/lib/nav';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';

interface Step {
  label: string;
  done: boolean;
  count: number;
  noun: string;
  link: string;
  addLink: string | null;
  hint: string;
}

/** The countries a country administrator covers, for the panel heading. */
function countryHeading(session: { adminCountryCodes: string[] }): string {
  const codes = session.adminCountryCodes;
  if (codes.length === 0) return 'Your countries';
  if (codes.length === 1) return `Organizations in ${codes[0]}`;
  return `Organizations in ${codes.join(', ')}`;
}

interface Counts {
  sites: number;
  members: number;
  agents: number;
  transporters: number;
}

const NONE: Counts = { sites: 0, members: 0, agents: 0, transporters: 0 };

/**
 * The landing page. What it shows depends on what the user may do, so a
 * platform administrator, a cooperative administrator and a washing-station
 * user each arrive somewhere useful.
 *
 * For an organization still being set up it doubles as a checklist: sites,
 * then members, then field agents and transporters. That is the order the API
 * needs them in — a session cannot open without a site, and an agent cannot be
 * assigned to one that does not exist.
 */
export default function HomePage() {
  const session = useSession();

  const first = session.user?.full_name.split(' ')[0] ?? '';
  const greeting = first ? `Hello, ${first}` : 'Kawaa';
  const role = roleSummary(session);
  const org = session.activeOrganization;
  const subtitle = org ? `${role} · ${org.name}` : role;

  /** Whether this user can actually act on the setup checklist. */
  const canSetUp = session.canAny('facility.read', 'member.read', 'agent.read', 'transporter.read');

  // Counts come from the same list endpoints the pages use. Each is guarded by
  // its read permission, so a role without it never triggers a 403.
  const counts = useResource<Counts>(
    async () => {
      if (!session.activeOrganizationId) return NONE;
      const [sites, members, agents, transporters] = await Promise.all([
        session.can('facility.read') ? api.all<Facility>('/facilities') : Promise.resolve([]),
        session.can('member.read') ? api.all<Member>('/members') : Promise.resolve([]),
        session.can('agent.read') ? api.all<Agent>('/agents') : Promise.resolve([]),
        session.can('transporter.read')
          ? api.all<Transporter>('/transporters')
          : Promise.resolve([]),
      ]);
      return {
        sites: sites.length,
        members: members.length,
        agents: agents.length,
        transporters: transporters.length,
      };
    },
    NONE,
    [session.activeOrganizationId],
  );

  const c = counts.value;
  const steps: Step[] = (
    [
      {
        visible: session.can('facility.read'),
        label: 'Sites and stations',
        count: c.sites,
        noun: c.sites === 1 ? 'site' : 'sites',
        done: c.sites > 0,
        link: '/sites',
        addLink: session.can('facility.manage') ? '/sites?add=1' : null,
        hint: 'Add each washing station, then the collection sites that feed it.',
      },
      {
        visible: session.can('member.read'),
        label: 'Members',
        count: c.members,
        noun: c.members === 1 ? 'member' : 'members',
        done: c.members > 1,
        link: '/users',
        addLink: session.can('member.manage') ? '/members/new' : null,
        hint: 'Add the managers and finance staff who work in this dashboard.',
      },
      {
        visible: session.can('agent.read'),
        label: 'Field agents',
        count: c.agents,
        noun: c.agents === 1 ? 'agent' : 'agents',
        done: c.agents > 0,
        link: '/agents',
        addLink: session.can('agent.manage') ? '/agents/new' : null,
        hint: 'Add the agents who will buy coffee on the phone.',
      },
      {
        visible: session.can('transporter.read'),
        label: 'Transporters',
        count: c.transporters,
        noun: c.transporters === 1 ? 'transporter' : 'transporters',
        done: c.transporters > 0,
        link: '/transporters',
        addLink: session.can('transporter.manage') ? '/transporters/new' : null,
        hint: 'Add whoever carries coffee from the farms, if anyone does.',
      },
    ] satisfies (Step & { visible: boolean })[]
  ).filter((s) => s.visible);

  // Charts for what this role works on. Without an organization chosen there is nothing to chart,
  // except for an administrator, whose panel is the organizations themselves.
  const panels = session.inAdminMode || session.activeOrganizationId ? panelsFor(session) : [];

  const allDone = steps.length > 0 && steps.every((s) => s.done);

  return (
    <>
      <PageHeader title={greeting} subtitle={subtitle} />

      {panels.length > 0 ? (
        <div className="mb-5">
          <DashboardPanels panels={panels} />
        </div>
      ) : null}

      {session.inAdminMode ? (
        <Card heading={session.adminLevel === 'national' ? countryHeading(session) : 'Platform'}>
          <p className="mb-4 text-sm text-muted">
            {session.adminLevel === 'national'
              ? 'Create an organization with its first administrator — its director — then they set up its sites and people.'
              : 'You are working on the platform itself. Create an organization with its first administrator, then sign in as them — or switch to it from the menu at the top — to set up its sites and people.'}
          </p>
          <div className="flex flex-wrap gap-2">
            <LinkButton href="/organizations">Organizations</LinkButton>
            {session.adminLevel === 'system' ? (
              <LinkButton href="/admins" variant="ghost">
                Administrators
              </LinkButton>
            ) : null}
          </div>
        </Card>
      ) : session.mustChooseOrganization ? (
        <Banner kind="info">
          You work in more than one organization. Choose one at the top of the page to carry on.
        </Banner>
      ) : session.hasNoOrganization ? (
        <Banner kind="warn">
          Your account is not a member of any organization yet. Ask an administrator to add you.
        </Banner>
      ) : canSetUp ? (
        <Card heading={`Setting up ${org?.name ?? 'your organization'}`}>
          {counts.isLoading ? (
            <Loading label="Checking what is set up…" />
          ) : (
            <>
              <p className="mb-4 text-sm text-muted">
                Work down this list. Each step needs the one above it: a buying season opens at a
                site, and agents and transporters are assigned to sites.
              </p>
              <ol className="flex flex-col gap-2">
                {steps.map((step, index) => (
                  <li
                    key={step.label}
                    className="flex flex-wrap items-center gap-3 rounded-field border border-line px-4 py-3"
                  >
                    <span
                      className={`flex size-6 shrink-0 items-center justify-center rounded-full text-xs font-bold ${
                        step.done ? 'bg-ok-soft text-ok' : 'bg-brand-soft text-brand-dark'
                      }`}
                    >
                      {step.done ? '✓' : index + 1}
                    </span>
                    <span className="flex-1">
                      <Link
                        href={step.link}
                        className="font-semibold text-ink underline decoration-line hover:decoration-brand"
                      >
                        {step.label}
                      </Link>
                      <span className="block text-sm text-muted">
                        {step.done ? `${step.count} ${step.noun}` : step.hint}
                      </span>
                    </span>
                    {step.addLink ? (
                      <LinkButton
                        href={step.addLink}
                        variant={step.done ? 'ghost' : 'primary'}
                        size="sm"
                      >
                        Add
                      </LinkButton>
                    ) : (
                      <Tag kind="warn">Not allowed for your role</Tag>
                    )}
                  </li>
                ))}
              </ol>

              {allDone ? (
                <div className="mt-4">
                  <Banner kind="ok">
                    The basics are in place. Buying seasons, prices and deliveries are handled in
                    the Kawaa app and the API for now; those screens are not built yet.
                  </Banner>
                </div>
              ) : null}
            </>
          )}
        </Card>
      ) : (
        <Card heading="What you can do here">
          <p className="mb-4 text-sm text-muted">
            This dashboard currently covers setting up an organization: its sites, members, field
            agents and transporters. Day-to-day collection happens in the Kawaa app on the phone.
          </p>
          <ul className="flex list-disc flex-col gap-1 pl-5 text-sm text-ink">
            {steps.map((step) => (
              <li key={step.label}>
                <Link href={step.link} className="underline decoration-line hover:decoration-brand">
                  {step.label}
                </Link>
              </li>
            ))}
            {steps.length === 0 ? (
              <li className="list-none text-muted">Nothing is available to your role yet.</li>
            ) : null}
          </ul>
        </Card>
      )}
    </>
  );
}
