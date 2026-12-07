'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { Confirm } from '@/components/ui/confirm';
import { SelectField } from '@/components/ui/fields';
import { Banner, Card, Empty, Tag } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { required, useForm } from '@/lib/form';
import { SITE_STATUSES, labelFor, type Facility, type Session } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { seasonActions, siteActions, siteTone } from '@/lib/seasons';
import { useSession } from '@/lib/session';

/** Which site a confirmation is about, and what it would do. */
interface Asking {
  facilityId: string;
  facilityName: string;
  action: 'close' | 'reopen';
}

/**
 * The collection sites buying in this season, and opening or closing one.
 *
 * A site is the unit that actually buys coffee: the season says "this harvest",
 * the site says "here, now". So a site is closed one at a time — a site that
 * has finished its harvest stops while its neighbours carry on — and the season
 * cannot close until every one of them has.
 *
 * `session.close` and `session.reopen` are site-scoped at the API, so a manager
 * who runs one site sees buttons on that site alone.
 */
export function Sites({ season, onChanged }: { season: Session; onChanged: () => void }) {
  const user = useSession();
  const canAdd = seasonActions(season, user).addSite;

  const [asking, setAsking] = useState<Asking | null>(null);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState('');

  const run = async (reason: string) => {
    if (!asking) return;
    // The API requires a reason to reopen a site and refuses without one.
    if (asking.action === 'reopen' && reason.trim() === '') {
      setFailure('Say why the site is being reopened. It goes in the season’s history.');
      return;
    }
    setBusy(true);
    setFailure('');
    try {
      await api.post<Session>(
        `/sessions/${season.id}/sites/${asking.facilityId}/${asking.action}`,
        reason.trim() ? { reason: reason.trim() } : {},
      );
      setAsking(null);
      onChanged();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Card heading="Collection sites">
      {season.sites.length === 0 ? (
        <Empty
          title="No site in this season"
          hint="Until a site is in the season, nobody can record a delivery against it."
        />
      ) : (
        <Table caption="Sites in this season">
          <thead>
            <tr>
              <th scope="col" className={TH}>
                Site
              </th>
              <th scope="col" className={TH}>
                Code
              </th>
              <th scope="col" className={TH}>
                Status
              </th>
              <th scope="col" className={TH}>
                Opened
              </th>
              <th scope="col" className={TH}>
                Closed
              </th>
              <th scope="col" className={TH}>
                <span className="sr-only">Actions</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {season.sites.map((site) => {
              const can = siteActions(season, site, user);
              return (
                <tr key={site.facility_id}>
                  <th scope="row" className={`${TD} font-semibold text-ink`}>
                    {site.facility_name}
                  </th>
                  <td className={`${TD} font-mono text-xs text-muted`}>{site.facility_code}</td>
                  <td className={TD}>
                    <Tag kind={siteTone(site.status)}>{labelFor(SITE_STATUSES, site.status)}</Tag>
                  </td>
                  <td className={`${TD} text-xs text-muted`}>{when(site.opened_at)}</td>
                  <td className={`${TD} text-xs text-muted`}>{when(site.closed_at)}</td>
                  <td className={`${TD} text-right whitespace-nowrap`}>
                    {can.close ? (
                      <Button
                        variant="ghost"
                        size="sm"
                        onPress={() =>
                          setAsking({
                            facilityId: site.facility_id,
                            facilityName: site.facility_name,
                            action: 'close',
                          })
                        }
                      >
                        Close site
                      </Button>
                    ) : null}
                    {can.reopen ? (
                      <Button
                        variant="ghost"
                        size="sm"
                        onPress={() =>
                          setAsking({
                            facilityId: site.facility_id,
                            facilityName: site.facility_name,
                            action: 'reopen',
                          })
                        }
                      >
                        Reopen site
                      </Button>
                    ) : null}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </Table>
      )}

      {asking ? (
        <div className="mt-4">
          <Confirm
            title={
              asking.action === 'close'
                ? `Close ${asking.facilityName}?`
                : `Reopen ${asking.facilityName}?`
            }
            detail={
              asking.action === 'close'
                ? 'It stops buying coffee. Deliveries already recorded there are unaffected, and the site can be reopened with a reason.'
                : 'It starts buying coffee again. This is recorded in the season’s history.'
            }
            confirmLabel={asking.action === 'close' ? 'Close site' : 'Reopen site'}
            danger={asking.action === 'close'}
            reasonLabel={
              asking.action === 'reopen' ? 'Why is it being reopened?' : 'Why (optional)'
            }
            busy={busy}
            onConfirm={(reason) => void run(reason)}
            onCancel={() => setAsking(null)}
          />
        </div>
      ) : null}

      {failure ? (
        <div className="mt-4">
          <Banner kind="danger">{failure}</Banner>
        </div>
      ) : null}

      {canAdd ? (
        <div className="mt-5 border-t border-line pt-5">
          <AddSite season={season} onAdded={onChanged} />
        </div>
      ) : null}
    </Card>
  );
}

/**
 * Adding a site to the season. In an open season the site opens immediately,
 * which is why the hint says so: the usual reason to add one mid-season is that
 * a site was missed, and it starts buying the moment it is added.
 */
function AddSite({ season, onAdded }: { season: Session; onAdded: () => void }) {
  const [failure, setFailure] = useState('');
  const facilities = useResource<Facility[]>(() => api.all<Facility>('/facilities'), [], []);

  const already = new Set(season.sites.map((s) => s.facility_id));
  /** Only active collection sites, and not one already in this season. */
  const options = facilities.value
    .filter((f) => f.type === 'collection_site' && f.status === 'active' && !already.has(f.id))
    .map((f) => ({ value: f.id, label: `${f.name} (${f.code})` }));

  const form = useForm<{ facility_id: string }>({
    initial: { facility_id: '' },
    rules: { facility_id: [required('Choose a site.')] },
    onSubmit: async (v) => {
      setFailure('');
      try {
        await api.post<Session>(`/sessions/${season.id}/sites`, { facility_id: v.facility_id });
        onAdded();
        return;
      } catch (e) {
        setFailure(errorMessage(e));
        return;
      }
    },
  });

  if (facilities.isLoading) return null;

  return (
    <form onSubmit={form.submit} className="flex flex-col gap-3" noValidate>
      <h3 className="text-sm font-bold text-ink">Add a site</h3>
      {options.length === 0 ? (
        <p className="text-sm text-muted">
          Every active collection site is already in this season.
        </p>
      ) : (
        <>
          <div className="max-w-md">
            <SelectField
              field={form.field('facility_id')}
              label="Site"
              options={options}
              placeholder="Choose a site…"
              hint={
                season.status === 'open'
                  ? 'In an open season the site starts buying immediately — so set its prices first.'
                  : 'It will start buying when the season is opened.'
              }
            />
          </div>
          <div>
            <Button type="submit" variant="secondary" size="sm" busy={form.submitting}>
              Add site
            </Button>
          </div>
        </>
      )}
      {failure ? <Banner kind="danger">{failure}</Banner> : null}
    </form>
  );
}

/** A timestamp as a short local date and time, or a dash. */
function when(value: string | null): string {
  if (!value) return '—';
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}
