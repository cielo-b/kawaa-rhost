'use client';

import { useState } from 'react';

import { Modal, ModalBody } from '@/components/ui/modal';
import { Button } from '@/components/ui/button';
import { Loading } from '@/components/ui/layout';
import { Select } from '@/components/ui/select';
import { api } from '@/lib/api';
import type { Member, MemberPermissions, Permission } from '@/lib/models';
import {
  choiceFor,
  choicesOf,
  effective,
  sameChoices,
  toOverrides,
  verbCounts,
  verbOf,
  type Choice,
  type Choices,
} from '@/lib/overrides';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';

/**
 * What one person can do, as a list of ticks. A ticked permission is one they hold today, from their
 * roles or from an exception already set; unticking it denies it, and ticking one they lack allows it.
 * Underneath it is saved as exceptions to their roles: only what differs from the roles is stored, and
 * the whole set is sent, as `PUT /members/{id}/permissions` replaces it.
 */
export function PermissionsModal({ member, onClose }: { member: Member; onClose: () => void }) {
  const session = useSession();
  const catalogue = useResource<Permission[]>(() => api.items<Permission>('/permissions'), [], []);
  // The API sends what their roles give together with the exceptions, so this does not depend on the
  // editor being allowed to read roles.
  const saved = useResource<MemberPermissions>(
    () => api.get<MemberPermissions>(`/members/${member.id}/permissions`),
    { role_permissions: [], roles: [], items: [] },
    [member.id],
  );

  const [draft, setDraft] = useState<Choices | null>(null);
  const [search, setSearch] = useState('');
  /** Show only permissions that allow this action, such as approve. Empty shows every action. */
  const [verb, setVerb] = useState('');
  const [saving, setSaving] = useState(false);
  const [failure, setFailure] = useState('');

  const loading = catalogue.isLoading || saved.isLoading;
  const before = choicesOf(saved.value.items);
  const choices = draft ?? before;
  const inherited = new Set(saved.value.role_permissions);
  // The API refuses to hand out what the editor does not hold; say so up front.
  const mayGrant = (code: string) => session.can('member.grant_any_role') || session.can(code);

  const needle = search.trim().toLowerCase();
  const shown = catalogue.value
    .filter((p) => !verb || verbOf(p.code) === verb)
    .filter(
      (p) => !needle || `${p.code} ${p.description} ${p.module}`.toLowerCase().includes(needle),
    )
    .sort((a, b) => a.module.localeCompare(b.module) || a.code.localeCompare(b.code));
  const rowOf = (p: Permission): Row => {
    const fromRole = inherited.has(p.code);
    const choice = choices[p.code] ?? 'inherit';
    return { permission: p, allowed: effective(choice, fromRole), choice, fromRole };
  };
  const rows = shown.map(rowOf);
  const otherRows = rows.filter((r) => !r.fromRole);
  const allowedCount = catalogue.value.filter((p) => rowOf(p).allowed).length;
  /** Every permission in the list at once, for "Check all" and "Uncheck all". */
  const setAll = (codes: string[], allowed: boolean) => {
    const next = { ...choices };
    for (const code of codes) {
      if (allowed && !inherited.has(code) && !mayGrant(code)) continue; // not the editor's to give
      next[code] = choiceFor(allowed, inherited.has(code));
    }
    setDraft(next);
  };
  /** Ticking back to what their roles give clears the exception; anything else stores one. */
  const toggle = (code: string, allowed: boolean) =>
    setDraft({ ...choices, [code]: choiceFor(allowed, inherited.has(code)) });
  const changed = draft !== null && !sameChoices(draft, before);

  const save = async () => {
    setSaving(true);
    setFailure('');
    try {
      await api.put(`/members/${member.id}/permissions`, { overrides: toOverrides(choices) });
      onClose();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal label={`Permissions for ${member.full_name}`} onClose={onClose} error={failure}>
      <ModalBody title={`Permissions for ${member.full_name}`}>
        <p className="mb-4 text-sm text-muted">
          Starts from what their {member.roles.length === 1 ? 'role gives' : 'roles give'} them, all
          ticked. Untick what this person should not have, so two people with the same role can end
          up with different permissions. Changing their roles later does not undo what you set here.
        </p>

        {loading ? (
          <Loading label="Loading permissions…" />
        ) : (
          <>
            <div className="mb-3 flex flex-wrap items-center gap-3">
              <label className="min-w-48 flex-1">
                <span className="sr-only">Search permissions</span>
                <input
                  type="search"
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                  placeholder="Search permissions…"
                  className="w-full rounded-field border border-line bg-white px-3 py-2 text-sm text-ink placeholder:text-muted/60"
                />
              </label>
              <label className="flex items-center gap-2 text-sm text-muted">
                Action
                <Select
                  value={verb}
                  onChange={setVerb}
                  placeholder="All actions"
                  options={verbCounts(catalogue.value.map((p) => p.code)).map((v) => ({
                    value: v.verb,
                    label: `${v.verb} (${v.count})`,
                  }))}
                  className="rounded-field border border-line bg-white px-3 py-2 text-sm font-semibold text-ink"
                />
              </label>
            </div>

            <p className="mb-2 text-sm font-semibold text-ink" role="status">
              {allowedCount} permission{allowedCount === 1 ? '' : 's'} allowed
              <span className="font-normal text-muted"> of {catalogue.value.length}</span>
            </p>

            <div className="max-h-[52vh] overflow-y-auto pr-1">
              {saved.value.roles.map((role) => {
                const codes = new Set(role.permissions);
                return (
                  <PermissionChecklist
                    key={role.code}
                    heading={`Role: ${role.name}`}
                    hint="Untick one to take it away from this person."
                    rows={rows.filter((r) => codes.has(r.permission.code))}
                    onToggle={toggle}
                    onSetAll={setAll}
                    canTick={mayGrant}
                    emptyText={needle || verb ? 'No match.' : 'This role gives no permissions.'}
                  />
                );
              })}
              {saved.value.roles.length === 0 ? (
                <p className="mt-2 text-sm text-muted">They have no role, so nothing is given.</p>
              ) : null}
              <details
                className="mt-4"
                open={(needle !== '' || verb !== '') && otherRows.length > 0}
              >
                <summary className="cursor-pointer text-sm font-semibold text-brand-dark">
                  Other permissions ({otherRows.length}), not given by their roles
                </summary>
                <PermissionChecklist
                  heading="Other permissions"
                  hint="Tick one to give it to this person on top of their roles."
                  rows={otherRows}
                  onToggle={toggle}
                  onSetAll={setAll}
                  canTick={mayGrant}
                  emptyText="No match."
                />
              </details>
            </div>

            <div className="mt-4 flex justify-end gap-2">
              <Button variant="ghost" onPress={onClose}>
                Cancel
              </Button>
              <Button busy={saving} disabled={!changed} onPress={() => void save()}>
                Save permissions
              </Button>
            </div>
          </>
        )}
      </ModalBody>
    </Modal>
  );
}

interface Row {
  permission: Permission;
  allowed: boolean;
  choice: Choice;
  fromRole: boolean;
}

/** A list of permissions as ticks, grouped by module. */
function PermissionChecklist({
  heading,
  hint,
  rows,
  onToggle,
  onSetAll,
  canTick,
  emptyText,
}: {
  heading?: string;
  hint: string;
  rows: Row[];
  onToggle: (code: string, allowed: boolean) => void;
  /** Ticks or unticks these permissions at once: the whole list, or one module's. */
  onSetAll: (codes: string[], allowed: boolean) => void;
  canTick: (code: string) => boolean;
  emptyText: string;
}) {
  const modules = [...new Set(rows.map((r) => r.permission.module))];
  return (
    <div className="mt-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        {heading ? <h3 className="text-sm font-bold text-ink">{heading}</h3> : <span />}
        {rows.length > 0 ? (
          <SetAllButtons
            what={heading ?? 'list'}
            onSetAll={(allowed) =>
              onSetAll(
                rows.map((r) => r.permission.code),
                allowed,
              )
            }
          />
        ) : null}
      </div>
      <p className="mb-2 text-xs text-muted">{hint}</p>
      {modules.map((module) => (
        <section key={module} aria-label={module} className="mb-3">
          <div className="mb-1 flex flex-wrap items-center justify-between gap-2">
            <h4 className="text-xs font-bold tracking-wide text-muted uppercase">{module}</h4>
            <SetAllButtons
              what={`${heading ? `${heading}, ` : ''}${module}`}
              onSetAll={(allowed) =>
                onSetAll(
                  rows.filter((r) => r.permission.module === module).map((r) => r.permission.code),
                  allowed,
                )
              }
            />
          </div>
          <ul className="divide-y divide-line rounded-card border border-line">
            {rows
              .filter((r) => r.permission.module === module)
              .map(({ permission: p, allowed, choice }) => {
                const blocked = !allowed && !canTick(p.code);
                return (
                  <li key={p.code}>
                    <label
                      className={`flex items-start gap-3 px-3 py-2 ${
                        blocked ? 'cursor-not-allowed opacity-60' : 'cursor-pointer'
                      }`}
                    >
                      <input
                        type="checkbox"
                        className="mt-1 size-4 shrink-0 accent-[var(--color-brand)]"
                        checked={allowed}
                        disabled={blocked}
                        onChange={(e) => onToggle(p.code, e.target.checked)}
                      />
                      <span className="min-w-0 flex-1">
                        <span className="block text-sm font-semibold text-ink">
                          {p.description}
                        </span>
                        <span className="block text-xs text-muted">
                          {p.code}
                          {blocked ? ' · you cannot give what you do not hold' : ''}
                        </span>
                      </span>
                      {choice === 'deny' ? (
                        <span className="shrink-0 rounded-full bg-danger-soft px-2 py-0.5 text-xs font-semibold text-danger">
                          Taken away
                        </span>
                      ) : choice === 'allow' ? (
                        <span className="shrink-0 rounded-full bg-ok-soft px-2 py-0.5 text-xs font-semibold text-ok">
                          Added
                        </span>
                      ) : null}
                    </label>
                  </li>
                );
              })}
          </ul>
        </section>
      ))}
      {rows.length === 0 ? <p className="py-2 text-sm text-muted">{emptyText}</p> : null}
    </div>
  );
}

/** "Check all" and "Uncheck all" for one group; `what` names the group for screen readers. */
function SetAllButtons({ what, onSetAll }: { what: string; onSetAll: (allowed: boolean) => void }) {
  const look =
    'rounded-field border border-line bg-white px-2.5 py-1 text-xs font-semibold text-brand-dark hover:bg-brand-soft';
  return (
    <span className="flex gap-2">
      <button
        type="button"
        onClick={() => onSetAll(true)}
        aria-label={`Check all: ${what}`}
        className={look}
      >
        Check all
      </button>
      <button
        type="button"
        onClick={() => onSetAll(false)}
        aria-label={`Uncheck all: ${what}`}
        className={look}
      >
        Uncheck all
      </button>
    </span>
  );
}
