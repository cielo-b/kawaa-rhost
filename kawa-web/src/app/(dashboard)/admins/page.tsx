'use client';

import { Fragment, useState } from 'react';

import { Guard } from '@/components/guards';
import { Button, LinkButton } from '@/components/ui/button';
import { Confirm } from '@/components/ui/confirm';
import { Banner, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { ADMIN_LEVELS, type Admin, labelFor } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';

export default function AdminsPage() {
  return (
    <Guard systemAdmin>
      <Admins />
    </Guard>
  );
}

/**
 * The administrators above cooperative level: the platform's own staff and the
 * country administrators who look after a country's organizations.
 *
 * A cooperative's own people are not here — they are members of their
 * organization, on /members.
 */
function Admins() {
  const session = useSession();
  // Only the system tier reaches this page at all, so it may always appoint.
  const canManage = session.adminLevel === 'system';

  /** The admin whose suspension is being confirmed. */
  const [asking, setAsking] = useState<string | null>(null);
  /** The admin whose two-step sign-in reset is being confirmed. */
  const [askingReset, setAskingReset] = useState<string | null>(null);
  const [notice, setNotice] = useState('');
  /** The admin currently being changed, so one row at a time. */
  const [working, setWorking] = useState<string | null>(null);
  const [failure, setFailure] = useState('');

  const admins = useResource<Admin[]>(() => api.items<Admin>('/admins'), [], []);

  const setStatus = async (a: Admin, status: 'active' | 'disabled', reason = '') => {
    setFailure('');
    setWorking(a.id);
    try {
      await api.patch<Admin>(`/admins/${a.id}`, {
        status,
        ...(reason.trim() ? { reason: reason.trim() } : {}),
      });
      setAsking(null);
      admins.reload();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setWorking(null);
    }
  };

  const resetTwoFactor = async (a: Admin) => {
    setFailure('');
    setNotice('');
    setWorking(a.id);
    try {
      await api.post(`/admins/${a.id}/2fa/reset`);
      setAskingReset(null);
      setNotice(`Two-step sign-in was reset for ${a.full_name}. Their sessions were ended.`);
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setWorking(null);
    }
  };

  return (
    <>
      <PageHeader
        title="Administrators"
        subtitle="The tier above the cooperatives: who runs the platform, and who onboards and supports cooperatives."
      >
        {canManage && session.creatableAdminLevels.length > 0 ? (
          <LinkButton href="/admins/new">Add administrator</LinkButton>
        ) : null}
      </PageHeader>

      {admins.isLoading ? (
        <Loading label="Loading administrators…" />
      ) : admins.error ? (
        <Banner kind="danger">{errorMessage(admins.error)}</Banner>
      ) : admins.value.length === 0 ? (
        <Empty
          title="No administrators yet"
          hint="Add a national administrator so they can register cooperatives and washing stations and support them."
        >
          {canManage && session.creatableAdminLevels.length > 0 ? (
            <LinkButton href="/admins/new">Add administrator</LinkButton>
          ) : null}
        </Empty>
      ) : (
        <>
          {failure ? (
            <div className="mb-4">
              <Banner kind="danger">{failure}</Banner>
            </div>
          ) : null}
          {notice ? (
            <div className="mb-4">
              <Banner kind="ok">{notice}</Banner>
            </div>
          ) : null}
          <Table caption="Administrators above the cooperative tier">
            <thead>
              <tr>
                <th scope="col" className={TH}>
                  Name
                </th>
                <th scope="col" className={TH}>
                  Level
                </th>
                <th scope="col" className={TH}>
                  Signs in with
                </th>
                <th scope="col" className={TH}>
                  Status
                </th>
                <th scope="col" className={TH}>
                  <span className="sr-only">Actions</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {admins.value.map((a) => (
                <Fragment key={a.id}>
                  <tr>
                    <th scope="row" className={`${TD} font-semibold text-ink`}>
                      {a.full_name}
                    </th>
                    <td className={TD}>
                      <Tag kind={a.level === 'system' ? 'info' : 'ok'}>
                        {labelFor(ADMIN_LEVELS, a.level)}
                      </Tag>
                      <span className="mt-0.5 block text-xs text-muted">
                        {a.level === 'system'
                          ? 'Runs the platform, appoints administrators'
                          : 'Onboards and supports cooperatives'}
                      </span>
                    </td>
                    <td className={`${TD} text-muted`}>{a.phone || a.email || '—'}</td>
                    <td className={TD}>
                      <Tag kind={a.status === 'active' ? 'ok' : 'warn'}>{a.status}</Tag>
                    </td>
                    <td className={`${TD} text-right`}>
                      {!canManage ? (
                        <span className="text-xs text-muted">—</span>
                      ) : a.user_id === session.user?.id ? (
                        // Suspending your own login would lock you out.
                        <span className="text-xs text-muted">You</span>
                      ) : a.status === 'active' ? (
                        <span className="inline-flex gap-2">
                          <Button
                            variant="ghost"
                            size="sm"
                            disabled={working !== null}
                            onPress={() => {
                              setFailure('');
                              setNotice('');
                              setAskingReset(a.id);
                            }}
                          >
                            Reset two-step
                          </Button>
                          <Button
                            variant="ghost"
                            size="sm"
                            disabled={working !== null}
                            onPress={() => {
                              setFailure('');
                              setNotice('');
                              setAsking(a.id);
                            }}
                          >
                            Disable
                          </Button>
                        </span>
                      ) : (
                        <Button
                          variant="secondary"
                          size="sm"
                          busy={working === a.id}
                          disabled={working !== null && working !== a.id}
                          onPress={() => void setStatus(a, 'active')}
                        >
                          Re-enable
                        </Button>
                      )}
                    </td>
                  </tr>
                  {askingReset === a.id ? (
                    <tr>
                      <td className={TD} colSpan={5}>
                        <Confirm
                          title={`Reset two-step sign-in for ${a.full_name}?`}
                          detail="They are signed out everywhere and can sign in with just their password until they set it up again."
                          confirmLabel="Reset"
                          danger
                          busy={working === a.id}
                          onConfirm={() => void resetTwoFactor(a)}
                          onCancel={() => setAskingReset(null)}
                        />
                      </td>
                    </tr>
                  ) : null}
                  {asking === a.id ? (
                    <tr>
                      <td className={TD} colSpan={5}>
                        <Confirm
                          title={`Disable ${a.full_name}?`}
                          detail="They are signed out at once and cannot sign in again until re-enabled. Their tier is kept, so re-enabling restores exactly what they had."
                          confirmLabel="Disable"
                          reasonLabel="Reason (kept in the audit log)"
                          danger
                          busy={working === a.id}
                          onConfirm={(reason) => void setStatus(a, 'disabled', reason)}
                          onCancel={() => setAsking(null)}
                        />
                      </td>
                    </tr>
                  ) : null}
                </Fragment>
              ))}
            </tbody>
          </Table>
        </>
      )}
    </>
  );
}
