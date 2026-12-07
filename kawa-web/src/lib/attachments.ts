import type { AttachmentOwnerType } from './models';

/** The most a file may weigh; the API refuses more. */
export const MAX_FILE_BYTES = 5 * 1024 * 1024;

/** What the file picker offers: a photo or a PDF. The API judges the real type from the bytes. */
export const ACCEPT = 'image/jpeg,image/png,image/webp,application/pdf';

const TYPES = new Set(ACCEPT.split(','));

/**
 * Why a chosen file will not be taken, in words for the person, or null when it is fine. The same checks
 * the API makes, so the person is told at once rather than after the record is saved.
 */
export function fileProblem(file: { name: string; size: number; type: string }): string | null {
  if (file.size === 0) return 'That file is empty.';
  if (file.size > MAX_FILE_BYTES)
    return `That file is too large. The most is ${MAX_FILE_BYTES / (1024 * 1024)} MB.`;
  if (file.type && !TYPES.has(file.type)) return 'Attach a photo (JPEG, PNG or WebP) or a PDF.';
  return null;
}

/** A size for people: "230 KB", "1.4 MB". */
export function sizeText(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${Math.round(bytes / 1024)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

/** What to call the record a file is attached to, in a sentence such as "Slips for this expense". */
export const OWNER_WORDS: Record<AttachmentOwnerType, string> = {
  expense: 'expense',
  cash_book_entry: 'cash book entry',
  sale_payment: 'payment',
  buyer_advance: 'advance',
  farmer_run: 'farmer payment run',
};

/**
 * Attaches the file chosen on a form, now that the record it belongs to has been saved. A failure does not
 * undo the record, so it comes back as words for the person instead of being thrown: the record is
 * there, and the slip can be attached again from it.
 */
export async function attachAfterSave(
  upload: () => Promise<unknown>,
  describe: (e: unknown) => string,
): Promise<string | null> {
  try {
    await upload();
    return null;
  } catch (e) {
    return describe(e);
  }
}

/**
 * The kind of record a slip can be attached to for a movement in the books, by where the movement came
 * from; null for movements that have no slip of their own, such as paying daily workers.
 */
export function ownerForSource(sourceType: string): AttachmentOwnerType | null {
  switch (sourceType) {
    case 'expense':
      return 'expense';
    case 'cash_book':
      return 'cash_book_entry';
    case 'stock_sale_payment':
      return 'sale_payment';
    case 'buyer_advance':
      return 'buyer_advance';
    case 'farmer_run':
      return 'farmer_run';
    default:
      return null;
  }
}

/** The records to ask about, grouped by kind and cut into the batches the API takes. */
export function countRequests(
  records: { type: AttachmentOwnerType; id: string }[],
  batch = 150,
): { type: AttachmentOwnerType; ids: string[] }[] {
  const byType = new Map<AttachmentOwnerType, Set<string>>();
  for (const r of records) {
    const set = byType.get(r.type) ?? new Set<string>();
    set.add(r.id);
    byType.set(r.type, set);
  }
  const out: { type: AttachmentOwnerType; ids: string[] }[] = [];
  for (const [type, set] of byType) {
    const all = [...set];
    for (let i = 0; i < all.length; i += batch) out.push({ type, ids: all.slice(i, i + batch) });
  }
  return out;
}

/** The permissions the API accepts for adding a slip to each kind of record; it checks again itself. */
const ATTACH_WITH: Record<AttachmentOwnerType, string[]> = {
  expense: ['expense.record', 'expense.approve', 'cashbook.record'],
  cash_book_entry: ['cashbook.record'],
  sale_payment: ['stock.payment.record'],
  buyer_advance: ['stock.payment.record'],
  farmer_run: ['payment.create', 'payment.execute'],
};

export function canAttachTo(
  type: AttachmentOwnerType,
  session: { canAny: (...codes: string[]) => boolean },
): boolean {
  return session.canAny(...ATTACH_WITH[type]);
}
