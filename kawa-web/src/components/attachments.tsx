'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { Banner, Loading } from '@/components/ui/layout';
import { SlipPicker } from '@/components/ui/slip-picker';
import { api } from '@/lib/api';
import { OWNER_WORDS, sizeText } from '@/lib/attachments';
import type { Attachment, AttachmentOwnerType } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';

/**
 * Opens a file in a new tab. The API wants the access token, so the file is fetched and shown from a local
 * address rather than linked to. The tab is opened first, while the click still counts, or a browser takes
 * it for a pop-up.
 */
async function openFile(a: Attachment) {
  const tab = window.open('about:blank', '_blank');
  try {
    const blob = await api.file(`/attachments/${a.id}/file`);
    const address = URL.createObjectURL(blob);
    if (tab) tab.location.href = address;
    else window.location.href = address;
    setTimeout(() => URL.revokeObjectURL(address), 5 * 60_000);
  } catch (e) {
    tab?.close();
    throw e;
  }
}

/**
 * The payment slips and receipts attached to one record: who attached each, to look at it, to take it off
 * (only its own uploader may), and to add another when `canAttach`.
 *
 * Without the permission to look at the record, the API refuses and nothing is shown.
 */
export function Attachments({
  ownerType,
  ownerId,
  canAttach,
  onChanged,
}: {
  ownerType: AttachmentOwnerType;
  ownerId: string;
  canAttach: boolean;
  /** Called after a file is added or removed, so a list showing a count can refresh. */
  onChanged?: () => void;
}) {
  const { user } = useSession();
  const files = useResource<Attachment[]>(
    () => api.items<Attachment>('/attachments', { owner_type: ownerType, owner_id: ownerId }),
    [],
    [ownerType, ownerId],
  );
  const [chosen, setChosen] = useState<File | null>(null);
  const [pickerKey, setPickerKey] = useState(0);
  const [busy, setBusy] = useState(false);
  /** What is in progress: 'attach', or the id of the slip being viewed or removed. */
  const [working, setWorking] = useState('');
  const [failure, setFailure] = useState('');

  const run = async (what: string, work: () => Promise<unknown>) => {
    setBusy(true);
    setWorking(what);
    setFailure('');
    try {
      await work();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setBusy(false);
      setWorking('');
    }
  };

  const attach = () =>
    run('attach', async () => {
      if (!chosen) return;
      await api.upload<Attachment>(
        '/attachments',
        { owner_type: ownerType, owner_id: ownerId },
        chosen,
      );
      setChosen(null);
      setPickerKey((k) => k + 1);
      files.reload();
      onChanged?.();
    });

  const remove = (a: Attachment) =>
    run(a.id, async () => {
      await api.delete(`/attachments/${a.id}`);
      files.reload();
      onChanged?.();
    });

  return (
    <section
      aria-label={`Slips for this ${OWNER_WORDS[ownerType]}`}
      className="flex flex-col gap-3"
    >
      <h3 className="text-sm font-bold text-ink">Slips and receipts</h3>
      {failure ? <Banner kind="danger">{failure}</Banner> : null}
      {files.error ? <Banner kind="danger">{errorMessage(files.error)}</Banner> : null}

      {files.isLoading && files.value.length === 0 ? (
        <Loading label="Loading the slips…" />
      ) : files.value.length === 0 ? (
        <p className="text-sm text-muted">Nothing is attached yet.</p>
      ) : (
        <ul className="flex flex-col divide-y divide-line/60 rounded-field border border-line bg-white">
          {files.value.map((a) => (
            <li key={a.id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
              <div className="min-w-0">
                <p className="truncate text-sm font-semibold text-ink">{a.file_name}</p>
                <p className="text-xs text-muted">
                  {sizeText(a.size_bytes)} · {a.uploaded_by_name || 'Someone'} ·{' '}
                  {a.uploaded_at.slice(0, 10)}
                </p>
              </div>
              <div className="flex gap-1">
                <Button
                  variant="ghost"
                  size="sm"
                  busy={working === a.id}
                  disabled={busy}
                  onPress={() => void run(a.id, () => openFile(a))}
                >
                  View <span className="sr-only">{a.file_name}</span>
                </Button>
                {user?.id === a.uploaded_by ? (
                  <Button
                    variant="ghost"
                    size="sm"
                    busy={working === a.id}
                    disabled={busy}
                    onPress={() => void remove(a)}
                  >
                    Remove <span className="sr-only">{a.file_name}</span>
                  </Button>
                ) : null}
              </div>
            </li>
          ))}
        </ul>
      )}

      {canAttach ? (
        <div className="flex flex-col gap-2">
          <SlipPicker key={pickerKey} file={chosen} onChange={setChosen} label="Attach another" />
          <div>
            <Button
              busy={working === 'attach'}
              disabled={!chosen || busy}
              onPress={() => void attach()}
            >
              Attach
            </Button>
          </div>
        </div>
      ) : null}
    </section>
  );
}
