import { loadAttachmentCounts } from './attachment-counts';
import type { AttachmentOwnerType } from './models';
import { useResource, type Resource } from './resource';

/** How many slips each of these records has, keyed by record id, reloaded when the records change. */
export function useSlipCounts(
  records: { type: AttachmentOwnerType; id: string }[],
): Resource<Record<string, number>> {
  return useResource<Record<string, number>>(
    () => (records.length > 0 ? loadAttachmentCounts(records) : Promise.resolve({})),
    {},
    [records.map((r) => r.id).join(',')],
  );
}
