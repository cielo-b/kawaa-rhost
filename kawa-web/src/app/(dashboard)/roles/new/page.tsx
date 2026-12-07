'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';

import { Guard } from '@/components/guards';
import { Button, LinkButton } from '@/components/ui/button';
import { TextField } from '@/components/ui/fields';
import { Banner, Card, Loading, PageHeader } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { required, useForm } from '@/lib/form';
import type { Permission, Role } from '@/lib/models';
import { ApiError, errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';

export default function RoleNewPage() {
  return (
    <Guard permissions={['role.manage']}>
      <RoleNew />
    </Guard>
  );
}

const INITIAL = { code: '', name: '', description: '' };

type Values = typeof INITIAL;

const SERVER_FIELDS = new Set<string>(Object.keys(INITIAL));

/**
 * Defines a role for this organization, out of the permissions the author
 * holds.
 *
 * Only permissions the signed-in user holds across the organization are
 * offered, because the API refuses the rest: otherwise defining a role would be
 * a way around the rule that nobody grants access beyond their own. The ones
 * they cannot use are still listed, greyed out, so the limit is visible rather
 * than looking like the catalogue is short.
 */
function RoleNew() {
  const session = useSession();
  const router = useRouter();

  const [failure, setFailure] = useState('');
  const [chosen, setChosen] = useState<string[]>([]);
  const [problem, setProblem] = useState('');

  const permissions = useResource<Permission[]>(
    () => api.items<Permission>('/permissions'),
    [],
    [],
  );

  // Grouped by module, as the roles screen shows them.
  const byModule = new Map<string, Permission[]>();
  for (const permission of [...permissions.value].sort((a, b) => a.code.localeCompare(b.code))) {
    byModule.set(permission.module, [...(byModule.get(permission.module) ?? []), permission]);
  }
  const modules = [...byModule.entries()].sort((a, b) => a[0].localeCompare(b[0]));

  const toggle = (code: string) =>
    setChosen((previous) =>
      previous.includes(code) ? previous.filter((c) => c !== code) : [...previous, code],
    );

  const form = useForm<Values>({
    initial: INITIAL,
    rules: {
      code: [required('Give the role a short code.')],
      name: [required('Give the role a name.')],
    },
    onSubmit: async (v) => {
      setFailure('');
      setProblem('');
      if (chosen.length === 0) {
        setProblem('Choose at least one permission, or the role would allow nothing.');
        return;
      }
      try {
        await api.post<Role>('/roles', {
          code: v.code.trim().toLowerCase(),
          name: v.name.trim(),
          ...(v.description.trim() ? { description: v.description.trim() } : {}),
          permissions: chosen,
        });
        router.push('/roles');
        return;
      } catch (e) {
        if (e instanceof ApiError && e.fields.length) {
          const unmapped = e.fields.filter((fe) => !SERVER_FIELDS.has(fe.field));
          if (unmapped.length) {
            setProblem(unmapped.map((fe) => `${fe.field}: ${fe.message}`).join('\n'));
          }
          return e.fields
            .filter((fe) => SERVER_FIELDS.has(fe.field))
            .map((fe) => ({
              kind: 'server',
              message: fe.message,
              field: fe.field as keyof Values,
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
        title="Define a role"
        subtitle="A bundle of permissions for a job the platform's own roles do not describe."
      >
        <LinkButton href="/roles" variant="ghost">
          Cancel
        </LinkButton>
      </PageHeader>

      <form onSubmit={form.submit} className="flex max-w-5xl flex-col gap-5" noValidate>
        <Card heading="Role">
          <div className="grid gap-4 sm:grid-cols-2">
            <TextField field={form.field('name')} label="Name" placeholder="Cherry Checker" />
            <TextField
              field={form.field('code')}
              label="Short code"
              placeholder="cherry_checker"
              hint="Lower-case letters, digits and underscores. It cannot be changed later, because reports and the field app read it."
            />
            <div className="sm:col-span-2">
              <TextField
                field={form.field('description')}
                label="Description"
                placeholder="Checks cherry quality on arrival"
              />
            </div>
          </div>
        </Card>

        <Card heading="What it allows">
          {permissions.isLoading ? (
            <Loading label="Loading permissions…" />
          ) : (
            <>
              <p className="mb-4 text-sm text-muted">
                Only permissions you hold yourself can go in a role. The rest are shown greyed out,
                so you can see what exists and ask someone who holds it.
              </p>
              <p className="mb-4 text-sm font-semibold text-ink">
                {chosen.length} {chosen.length === 1 ? 'permission' : 'permissions'} chosen
              </p>

              <div className="gap-x-10 sm:columns-2">
                {modules.map(([moduleName, list]) => (
                  <fieldset
                    key={moduleName}
                    className="mb-5 flex break-inside-avoid flex-col gap-0.5"
                  >
                    <legend className="mb-1 text-[11px] font-semibold tracking-widest text-muted uppercase">
                      {moduleName}
                    </legend>
                    {list.map((permission) => {
                      const held = session.can(permission.code);
                      return (
                        <label
                          key={permission.code}
                          title={permission.code}
                          className={`-mx-2 flex items-baseline gap-2.5 rounded-field px-2 py-1 ${
                            held
                              ? 'cursor-pointer hover:bg-brand-soft/50'
                              : 'cursor-not-allowed opacity-50'
                          }`}
                        >
                          <input
                            type="checkbox"
                            className="size-4 shrink-0 self-center accent-brand"
                            checked={chosen.includes(permission.code)}
                            disabled={!held}
                            onChange={() => toggle(permission.code)}
                          />
                          <span className="text-sm text-ink">{permission.description}</span>
                          {held ? null : (
                            <span className="ml-auto shrink-0 text-[11px] text-muted">
                              not yours
                            </span>
                          )}
                        </label>
                      );
                    })}
                  </fieldset>
                ))}
              </div>

              {problem ? (
                <p className="mt-3 text-sm font-medium text-danger" role="alert">
                  {problem}
                </p>
              ) : null}
            </>
          )}
        </Card>

        {failure ? <Banner kind="danger">{failure}</Banner> : null}

        <div className="flex gap-2">
          <Button type="submit" busy={form.submitting}>
            Define role
          </Button>
          <LinkButton href="/roles" variant="ghost">
            Cancel
          </LinkButton>
        </div>
      </form>
    </>
  );
}
