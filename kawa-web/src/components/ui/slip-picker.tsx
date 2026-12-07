'use client';

import { useId, useRef, useState } from 'react';

import { Button } from './button';

import { ACCEPT, fileProblem, sizeText } from '@/lib/attachments';

/**
 * Choosing a payment slip or receipt to attach: a photo or a PDF. It only holds the choice; the page that
 * owns the form sends the file once the record is saved. On a phone the picker offers the camera.
 *
 * A file that will not be taken is refused here with the reason, so nobody finds out after saving.
 */
export function SlipPicker({
  file,
  onChange,
  label = 'Payment slip or receipt',
  hint = 'A photo or a PDF, up to 5 MB. Optional.',
}: {
  file: File | null;
  onChange: (file: File | null) => void;
  label?: string;
  hint?: string;
}) {
  const id = useId();
  const input = useRef<HTMLInputElement>(null);
  const [problem, setProblem] = useState('');

  return (
    <div className="flex flex-col gap-1.5">
      <label htmlFor={id} className="text-sm font-semibold text-ink">
        {label}
      </label>
      <input
        ref={input}
        id={id}
        type="file"
        accept={ACCEPT}
        aria-describedby={`${id}-note`}
        aria-invalid={problem ? true : undefined}
        className="w-full rounded-field border border-line bg-white px-3 py-2 text-sm text-ink file:mr-3 file:rounded-field file:border-0 file:bg-brand-soft file:px-3 file:py-1.5 file:text-sm file:font-semibold file:text-brand-dark"
        onChange={(e) => {
          const chosen = e.target.files?.[0] ?? null;
          const why = chosen ? fileProblem(chosen) : null;
          setProblem(why ?? '');
          if (why) {
            e.target.value = '';
            onChange(null);
          } else {
            onChange(chosen);
          }
        }}
      />
      <p
        id={`${id}-note`}
        className={`text-sm ${problem ? 'font-medium text-danger' : 'text-muted'}`}
      >
        {problem || (file ? `${file.name} · ${sizeText(file.size)}` : hint)}
      </p>
      {file ? (
        <div>
          <Button
            variant="ghost"
            size="sm"
            onPress={() => {
              if (input.current) input.current.value = '';
              setProblem('');
              onChange(null);
            }}
          >
            Remove the file
          </Button>
        </div>
      ) : null}
    </div>
  );
}
