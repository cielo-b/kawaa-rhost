'use client';

import { useState } from 'react';

import { PriceApprovals } from './price-approvals';
import { RulesForm } from './rules-form';

import { Guard } from '@/components/guards';
import { Button, LinkButton } from '@/components/ui/button';
import { Banner, Card, Loading, PageHeader } from '@/components/ui/layout';
import { Modal, ModalBody } from '@/components/ui/modal';
import { api } from '@/lib/api';
import { APPROVAL_KINDS, bandLine, bandsOf } from '@/lib/approvals';
import type { ApprovalKind, ApprovalRules } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { useSession } from '@/lib/session';
import { useResource } from '@/lib/resource';

export default function ApprovalRulesPage() {
  return (
    <Guard orgWide permissions={['approval.manage']}>
      <ApprovalRulesView />
    </Guard>
  );
}

/**
 * Who must approve a payment, and how many of them, by amount. A payment that waits for approval is
 * carried out only once enough of the right people have approved it. With no rule, one person who may
 * approve is enough.
 */
function ApprovalRulesView() {
  const rules = useResource<ApprovalRules | null>(
    () => api.get<ApprovalRules>('/approval-rules'),
    null,
    [],
  );
  const session = useSession();
  const [editing, setEditing] = useState<ApprovalKind | null>(null);
  const [failure, setFailure] = useState('');
  const [done, setDone] = useState('');

  const kind = APPROVAL_KINDS.find((k) => k.value === editing);
  const close = () => {
    setEditing(null);
    setFailure('');
  };

  return (
    <>
      <PageHeader
        title="Who approves"
        subtitle="How many people must approve a payment before it goes ahead, and who they may be, depending on the amount."
      >
        <LinkButton href="/limits" variant="secondary">
          ← All limits
        </LinkButton>
      </PageHeader>

      {done ? <Banner kind="ok">{done}</Banner> : null}
      {rules.error ? (
        <Banner kind="danger">{errorMessage(rules.error)}</Banner>
      ) : !rules.value ? (
        <Loading label="Loading the rules…" />
      ) : (
        <div className="grid max-w-5xl gap-5 lg:grid-cols-2">
          <PriceApprovals
            required={session.activeOrganization?.price_approvals_required ?? 1}
            onSaved={() => {
              setDone('How many people approve prices is saved.');
              void session.refreshMe();
            }}
          />
          {APPROVAL_KINDS.map((k) => {
            const bands = bandsOf(rules.value?.items ?? [], k.value);
            return (
              <Card key={k.value} heading={k.label}>
                <div className="flex flex-col gap-3">
                  <p className="text-sm text-muted">{k.hint}</p>
                  {bands.length === 0 ? (
                    <p className="text-base font-semibold text-ink">
                      One approver, anyone who may approve. No rule has been set.
                    </p>
                  ) : (
                    <ul className="flex flex-col gap-1.5">
                      {bands.map((_, i) => (
                        <li key={i} className="text-sm font-semibold text-ink">
                          {bandLine(bands, i, rules.value?.currency ?? 'RWF')}
                        </li>
                      ))}
                    </ul>
                  )}
                  <div>
                    <Button
                      variant="secondary"
                      onPress={() => {
                        setDone('');
                        setFailure('');
                        setEditing(k.value);
                      }}
                    >
                      Change<span className="sr-only"> the rules for {k.label}</span>
                    </Button>
                  </div>
                </div>
              </Card>
            );
          })}
        </div>
      )}

      {editing && kind && rules.value ? (
        <Modal label={`Who approves ${kind.label}`} size="lg" error={failure} onClose={close}>
          <ModalBody title={`Who approves ${kind.label.toLowerCase()}`}>
            <RulesForm
              key={editing}
              kind={editing}
              currency={rules.value.currency}
              bands={bandsOf(rules.value.items, editing)}
              onClose={close}
              onFailure={setFailure}
              onSaved={() => {
                setEditing(null);
                setFailure('');
                setDone(`The rules for ${kind.label.toLowerCase()} are saved.`);
                rules.reload();
              }}
            />
          </ModalBody>
        </Modal>
      ) : null}
    </>
  );
}
