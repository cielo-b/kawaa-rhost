'use client';

import { api } from '@/lib/api';
import { callable } from '@/lib/approvals';
import type { ApprovalContact } from '@/lib/models';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';

/**
 * Who to call to get something approved, with a link that dials. It shows on whatever is waiting, so the
 * person waiting can ring the approver instead of just waiting. Shows nothing when there is nobody to call.
 */
export function CallApprovers({
  people,
  userId,
  skip,
}: {
  people: ApprovalContact[] | undefined;
  /** The signed-in person: they cannot approve their own, so they are left out. */
  userId: string | null;
  /** Others to leave out, such as whoever proposed it. */
  skip?: (string | null)[];
}) {
  const list = callable(people, userId, skip);
  if (list.length === 0) return null;
  return (
    <span className="block text-xs text-muted">
      Call to approve:{' '}
      {list.map((p, i) => (
        <span key={p.id}>
          {i > 0 ? ', ' : ''}
          {p.phone ? (
            <a href={`tel:${p.phone}`} className="font-medium text-ink underline">
              {p.name} {p.phone}
            </a>
          ) : (
            <span>{p.name} (no number)</span>
          )}
        </span>
      ))}
    </span>
  );
}

/**
 * Who to call to approve a proposed price or transport rate. They are loaded here, since the price and
 * rate lists carry no people. Whoever proposed it is not on the list a proposer would call.
 */
export function PricingApprovers() {
  const user = useSession();
  const people = useResource<ApprovalContact[]>(
    () => api.items<ApprovalContact>('/prices/approvers'),
    [],
    [],
  );
  if (people.isLoading || people.error) return null;
  return <CallApprovers people={people.value} userId={user.user?.id ?? null} />;
}
