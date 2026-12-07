import { api } from './api';
import { attachAfterSave } from './attachments';
import type { AttachmentOwnerType } from './models';
import { errorMessage } from './problem';

/**
 * Attaches the slip chosen on a form to the record just saved. Returns why it failed, in words, or null
 * when it went up or there was no file: the record is saved either way, so a failure is told, not thrown.
 */
export function sendSlip(
  type: AttachmentOwnerType,
  recordId: string,
  file: File | null,
): Promise<string | null> {
  if (!file) return Promise.resolve(null);
  return attachAfterSave(
    () => api.upload('/attachments', { owner_type: type, owner_id: recordId }, file),
    errorMessage,
  );
}
