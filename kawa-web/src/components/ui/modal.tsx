'use client';

import { useEffect, useRef, type ReactNode } from 'react';

import { Banner } from './layout';

/** How wide the dialog is: `md` for a short form of a few fields, `lg` for a long one. */
export type ModalSize = 'md' | 'lg';

const WIDTH: Record<ModalSize, string> = {
  md: 'w-[min(36rem,94vw)]',
  lg: 'w-[min(56rem,94vw)]',
};

/**
 * A dialog over the page, for a form that should open only when asked for rather than sit on the
 * page. It is the browser's own modal `<dialog>`, so focus moves into it, Tab stays inside, Escape
 * closes it and focus goes back to what opened it. Render it only while it is open: mounting opens
 * it, unmounting closes it.
 *
 * Clicking the dark area outside the form closes it too. `label` names the dialog for screen
 * readers; the form inside keeps its own visible heading.
 *
 * `error` is shown at the top of the dialog. A failure belongs here, where it can be seen: the
 * page behind a modal dialog is covered and cannot be read or reached while it is open.
 *
 * A card put directly inside is flattened, so the dialog's own border is the only one.
 */
export function Modal({
  label,
  onClose,
  children,
  error,
  size = 'lg',
}: {
  label: string;
  onClose: () => void;
  children: ReactNode;
  error?: string;
  size?: ModalSize;
}) {
  const ref = useRef<HTMLDialogElement>(null);

  useEffect(() => {
    const dialog = ref.current;
    if (!dialog) return;
    // jsdom has no showModal; there the dialog is simply open.
    if (typeof dialog.showModal === 'function') dialog.showModal();
    else dialog.setAttribute('open', '');
    return () => {
      if (typeof dialog.close === 'function') dialog.close();
    };
  }, []);

  return (
    <dialog
      ref={ref}
      aria-label={label}
      onCancel={(e) => {
        if (e.target !== ref.current) return; // a dialog opened over this one closes alone
        e.preventDefault(); // Escape: let the page decide, so it unmounts us
        onClose();
      }}
      onClick={(e) => {
        if (e.target === ref.current) onClose(); // the backdrop is the dialog element itself
      }}
      className={`m-auto max-h-[92vh] ${WIDTH[size]} overflow-y-auto rounded-card border border-line bg-white p-0 text-ink shadow-xl backdrop:bg-black/40 [&>section]:rounded-none [&>section]:border-0 [&>section]:shadow-none`}
    >
      {error ? (
        <div className="px-5 pt-5">
          <Banner kind="danger">{error}</Banner>
        </div>
      ) : null}
      {children}
    </dialog>
  );
}

/**
 * A title and padding for a form that has no card of its own, so it sits properly in a dialog. A
 * form that is already a card does not need it.
 */
export function ModalBody({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="p-5">
      <h2 className="mb-3 text-base font-bold text-ink">{title}</h2>
      {children}
    </section>
  );
}
