import { api } from './api';
import { countRequests } from './attachments';
import type { AttachmentOwnerType } from './models';

/** How many slips each of these records has, keyed by record id. Records with none are left out. */
export async function loadAttachmentCounts(
  records: { type: AttachmentOwnerType; id: string }[],
): Promise<Record<string, number>> {
  const answers = await Promise.all(
    countRequests(records).map((r) =>
      api.get<{ counts: Record<string, number> }>('/attachments/counts', {
        owner_type: r.type,
        ids: r.ids.join(','),
      }),
    ),
  );
  return Object.assign({}, ...answers.map((a) => a.counts)) as Record<string, number>;
}
