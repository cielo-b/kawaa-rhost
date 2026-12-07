'use client';

import Link from 'next/link';

import { Guard } from '@/components/guards';
import { LinkButton } from '@/components/ui/button';
import { Banner, Card, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import {
  COFFEE_FORM_PLACES,
  isFarmerBought,
  labelFor,
  type CoffeeType,
  type Grade,
} from '@/lib/models';
import { gradedForms } from '@/lib/grades';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';

export default function GradesPage() {
  return (
    <Guard permissions={['pricing.view']}>
      <Grades />
    </Guard>
  );
}

/**
 * The coffee grades a price can be set against.
 *
 * This is the catalog the whole pricing feature is built on: a price is
 * organization × season × site × grade, so a grade that does not exist is a
 * price that cannot be set, and coffee of that quality cannot be bought. A
 * grade belongs to one coffee type (Arabica, Robusta) and one form (cherry,
 * parchment, green), because the same letter means a different thing for
 * cherry than for green coffee.
 *
 * Grades are deactivated rather than deleted: deliveries keep the grade they
 * were bought at, so removing one would orphan its history.
 */
function Grades() {
  const user = useSession();
  const canManage = user.can('grade.manage');

  // The dry mill's screens are registered and kept at the dry mill.
  const grades = useResource<Grade[]>(
    async () => (await api.items<Grade>('/grades')).filter((g) => !g.is_screen),
    [],
    [],
  );
  const types = useResource<CoffeeType[]>(() => api.items<CoffeeType>('/coffee-types'), [], []);

  /** Grouped by form, because that is how a price list reads. */
  const byForm = gradedForms(user.hasDryMill)
    .map((form) => ({
      form,
      grades: grades.value
        .filter((g) => g.coffee_form === form.value)
        .sort((a, b) => a.sort_order - b.sort_order || a.code.localeCompare(b.code)),
    }))
    .filter((group) => group.grades.length > 0);

  return (
    <>
      <PageHeader
        title="Coffee grades"
        subtitle="What a price is set against. A grade with no price at a site means that site cannot buy that coffee."
      >
        {canManage ? <LinkButton href="/grades/new">Add grade</LinkButton> : null}
        {canManage ? (
          <LinkButton href="/grades/types/new" variant="ghost">
            Add coffee type
          </LinkButton>
        ) : null}
      </PageHeader>

      {grades.isLoading || types.isLoading ? (
        <Loading label="Loading grades…" />
      ) : grades.error ? (
        <Banner kind="danger">{errorMessage(grades.error)}</Banner>
      ) : (
        <div className="flex flex-col gap-5">
          {types.value.length === 0 ? (
            <Banner kind="warn">
              No coffee is defined yet. A grade belongs to a coffee, so that comes first.
            </Banner>
          ) : (
            <Card heading="Coffee types">
              <p className="mb-3 text-sm text-muted">
                The coffees the cooperative buys. Each is graded and priced separately, so a grade
                belongs to one of them.
              </p>
              <ul className="flex flex-wrap gap-2">
                {types.value.map((t) => (
                  <li key={t.id} className="rounded-field border border-line px-3 py-1.5 text-sm">
                    <span className="font-semibold text-ink">{t.name}</span>
                    <span className="ml-2 font-mono text-xs text-muted">{t.code}</span>
                    {t.status !== 'active' ? (
                      <span className="ml-2">
                        <Tag kind="info">{t.status}</Tag>
                      </span>
                    ) : null}
                  </li>
                ))}
              </ul>
            </Card>
          )}

          {grades.value.length === 0 ? (
            <Empty
              title="No grades yet"
              hint="Add the grades the cooperative buys — usually A, B and C for cherry — then set a price for each at every site."
            >
              {canManage ? <LinkButton href="/grades/new">Add grade</LinkButton> : null}
            </Empty>
          ) : (
            byForm.map((group) => (
              <Card
                key={group.form.value}
                heading={`${labelFor(COFFEE_FORM_PLACES, group.form.value)} · ${group.form.label}`}
                padded={false}
              >
                <p className="px-4 pt-3 text-sm text-muted">
                  {isFarmerBought(group.form.value)
                    ? 'Bought from farmers, so a buying season sets a price per site for each of these.'
                    : 'Produced by the cooperative rather than bought, so a buying season sets no price for these.'}
                </p>
                <Table caption={`${group.form.label} grades`}>
                  <thead>
                    <tr>
                      <th scope="col" className={TH}>
                        Name
                      </th>
                      <th scope="col" className={TH}>
                        Code
                      </th>
                      <th scope="col" className={TH}>
                        Coffee type
                      </th>
                      <th scope="col" className={TH}>
                        Order
                      </th>
                      <th scope="col" className={TH}>
                        Status
                      </th>
                      <th scope="col" className={TH}>
                        Description
                      </th>
                      <th scope="col" className={TH}>
                        <span className="sr-only">Actions</span>
                      </th>
                    </tr>
                  </thead>
                  <tbody>
                    {group.grades.map((g) => (
                      <tr key={g.id}>
                        <th scope="row" className={`${TD} font-semibold text-ink`}>
                          {g.name}
                        </th>
                        <td className={`${TD} font-mono text-xs text-muted`}>{g.code}</td>
                        <td className={`${TD} font-mono text-xs text-muted`}>{g.coffee_type}</td>
                        <td className={TD}>{g.sort_order}</td>
                        <td className={TD}>
                          <Tag kind={g.status === 'active' ? 'ok' : 'info'}>{g.status}</Tag>
                        </td>
                        <td className={`${TD} text-muted`}>{g.description ?? '—'}</td>
                        <td className={`${TD} text-right whitespace-nowrap`}>
                          {canManage ? (
                            <Link
                              href={`/grades/edit?id=${g.id}`}
                              className="font-semibold text-brand-dark underline"
                            >
                              Edit
                            </Link>
                          ) : null}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </Table>
              </Card>
            ))
          )}

          {user.hasDryMill ? (
            <p className="text-sm text-muted">
              Green coffee is sorted by screen, not graded here. Screens are registered on the{' '}
              {user.can('drymill.read') ? (
                <Link href="/dry-mill" className="font-semibold text-brand-dark underline">
                  Dry mill page
                </Link>
              ) : (
                'Dry mill page'
              )}
              .
            </p>
          ) : null}

          <p className="text-sm text-muted">
            A grade belongs to one stage of the chain, because the same letter means a different
            thing at each: at a collection site it is a band of ripe cherry bought from a farmer, at
            the dry mill a screen size of green coffee the cooperative produced itself.
          </p>
        </div>
      )}
    </>
  );
}
