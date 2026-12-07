'use client';

import { useId, useRef, useState } from 'react';

import { Button } from '@/components/ui/button';
import { Confirm } from '@/components/ui/confirm';
import { Banner, Card } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { APK_TYPE, apkProblem, formatSize } from '@/lib/app-download';
import type { AppDownload } from '@/lib/models';
import { errorMessage } from '@/lib/problem';

/**
 * Choosing a build and sending it. It is confirmed before it goes, because from the moment it arrives
 * it is what every phone is offered. The file is large, so how far it has got is shown.
 */
export function UploadForm({
  replacing,
  onUploaded,
}: {
  /** There is a build on the server already, which this one takes the place of. */
  replacing: boolean;
  onUploaded: () => void;
}) {
  const id = useId();
  const input = useRef<HTMLInputElement>(null);
  const [file, setFile] = useState<File | null>(null);
  const [confirming, setConfirming] = useState(false);
  /** How much has been sent, from 0 to 1; null while nothing is being sent. */
  const [sent, setSent] = useState<number | null>(null);
  const [failure, setFailure] = useState('');
  const [done, setDone] = useState(false);
  const sending = sent !== null;
  const problem = file ? apkProblem(file) : null;

  const choose = (next: File | null) => {
    setFile(next);
    setConfirming(false);
    setFailure('');
    setDone(false);
  };

  const upload = async () => {
    if (!file) return;
    setConfirming(false);
    setFailure('');
    setSent(0);
    try {
      await api.sendFile<AppDownload>('/platform/app/android', file, APK_TYPE, setSent);
      choose(null);
      if (input.current) input.current.value = '';
      setDone(true);
      onUploaded();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setSent(null);
    }
  };

  return (
    <Card heading="Upload a new version">
      <div className="flex flex-col gap-4">
        <div className="flex flex-col gap-1.5">
          <label htmlFor={id} className="text-sm font-semibold text-ink">
            App file (.apk)
          </label>
          <input
            ref={input}
            id={id}
            type="file"
            accept={`.apk,${APK_TYPE}`}
            disabled={sending}
            aria-describedby={`${id}-note`}
            onChange={(e) => choose(e.target.files?.[0] ?? null)}
            className="text-sm text-ink"
          />
          <p id={`${id}-note`} className="text-sm text-muted">
            The release build, signed with the same key as the version on the phones, or they will
            refuse to update.
          </p>
        </div>

        {problem ? (
          <p className="text-sm font-medium text-danger" role="alert">
            {problem}
          </p>
        ) : null}
        {failure ? <Banner kind="danger">{failure}</Banner> : null}
        {done ? <Banner kind="ok">Uploaded. Phones now download this version.</Banner> : null}

        {sending ? (
          <div className="flex flex-col gap-1.5" role="status">
            <progress
              value={sent}
              max={1}
              aria-label="Upload progress"
              className="w-full accent-brand"
            />
            <p className="text-sm text-muted">
              {sent < 1
                ? `Sending, ${Math.floor(sent * 100)}%. Keep this page open.`
                : 'Sent. The server is checking the file…'}
            </p>
          </div>
        ) : confirming && file ? (
          <Confirm
            title={`Upload ${file.name} (${formatSize(file.size)})?`}
            detail={
              replacing
                ? 'Every phone will be offered this version instead of the one on the server now.'
                : 'Every phone will be able to download and install it.'
            }
            confirmLabel="Upload"
            onConfirm={() => void upload()}
            onCancel={() => setConfirming(false)}
          />
        ) : (
          <div>
            <Button disabled={!file || problem !== null} onPress={() => setConfirming(true)}>
              Upload
            </Button>
          </div>
        )}
      </div>
    </Card>
  );
}
