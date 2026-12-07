'use client';

import { Guard } from '@/components/guards';
import { LinkButton } from '@/components/ui/button';
import { Banner, Card, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { SESSION_STATUSES, labelFor, type Session } from '@/lib/models';
import { useQueryParam } from '@/lib/query-param';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { seasonActions, seasonDates, seasonTone } from '@/lib/seasons';
import { useSession } from '@/lib/session';
import { withSeason } from '@/lib/use-season';
import { EditSeason } from './edit';
import { History } from './history';
import { Lifecycle } from './lifecycle';
import { Sites } from './sites';

/** The same permissions the API accepts on GET /sessions/{id}. */
const READ = [
  'pricing.view',
  'session.create',
  'session.open',
  'session.close',
  'collection.create',
];

export default function SeasonDetailPage() {
  return (
    <Guard permissions={READ}>
      <SeasonDetail />
    </Guard>
  );
}

/**
 * One buying season: its sites, its state, and what may be done to it next.
 *
 * The id comes from the query string rather than a route parameter because the
 * app is a static export — there is no server to render `/seasons/[id]`, and
 * `generateStaticParams` cannot know a cooperative's seasons at build time.
 * This matches `/users/edit?id=`.
 */
function SeasonDetail() {
  const user = useSession();
  const id = useQueryParam('id');

  const season = useResource<Session | null>(
    () => (id ? api.get<Session>(`/sessions/${id}`) : Promise.resolve(null)),
    null,
    [id],
  );

  if (!id) {
    return (
      <>
        <PageHeader title="Season" />
        <Banner kind="warn">No season was chosen.</Banner>
        <div className="mt-4">
          <LinkButton href="/seasons" variant="ghost">
            Back to seasons
          </LinkButton>
        </div>
      </>
    );
  }

  if (season.isLoading) return <Loading label="Loading season…" />;
  if (season.error) return <Banner kind="danger">{errorMessage(season.error)}</Banner>;

  const value = season.value;
  if (!value) return <Banner kind="warn">This season was not found.</Banner>;

  const can = seasonActions(value, user);

  return (
    <>
      <PageHeader title={value.name} subtitle={`${value.code} · ${seasonDates(value)}`}>
        <LinkButton href={`/seasons/stats?id=${value.id}`} variant="secondary">
          Statistics
        </LinkButton>
        <LinkButton href={withSeason('/pricing', value.id)} variant="secondary">
          Prices
        </LinkButton>
        <LinkButton href="/seasons" variant="ghost">
          All seasons
        </LinkButton>
      </PageHeader>

      <div className="flex flex-col gap-5">
        <Card>
          <div className="flex flex-wrap items-center gap-4">
            <Tag kind={seasonTone(value.status)}>{labelFor(SESSION_STATUSES, value.status)}</Tag>
            <span className="text-sm text-muted">
              {value.sites.filter((s) => s.status === 'open').length} of {value.sites.length} sites
              buying
            </span>
            <span className="text-sm text-muted">{value.currency}</span>
            {value.reopen_count > 0 ? (
              <span className="text-sm font-medium text-warn">Reopened {value.reopen_count}×</span>
            ) : null}
          </div>
          {value.notes ? <p className="mt-3 text-sm text-ink">{value.notes}</p> : null}
          <div className="mt-4">
            <Lifecycle season={value} onChanged={season.reload} />
          </div>
        </Card>

        {can.price ? (
          <Banner kind="info">
            A site can only buy a grade it has an approved price for — there is no fallback price.
            {value.status === 'draft'
              ? ' Check the price board before opening this season.'
              : ' Check the price board whenever a site or a grade is added.'}
          </Banner>
        ) : null}

        <Sites season={value} onChanged={season.reload} />

        {can.edit ? <EditSeason season={value} onSaved={season.reload} /> : null}

        <History events={value.events ?? []} sites={value.sites} />
      </div>
    </>
  );
}
