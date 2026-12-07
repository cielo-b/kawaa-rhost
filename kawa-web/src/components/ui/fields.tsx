'use client';

import { useState } from 'react';

import type { Field, ValidationError } from '@/lib/form';
import { Select } from './select';

/**
 * Wording for the rules that do not carry their own message, so a required
 * field never shows an empty error.
 */
const FALLBACK: Record<string, string> = {
  required: 'This is needed.',
  email: 'Enter a valid email address.',
  minLength: 'This is too short.',
  maxLength: 'This is too long.',
  min: 'This is too small.',
  max: 'This is too large.',
  pattern: 'This is not in the expected format.',
  server: 'The server refused this value.',
};

export function errorText(e: ValidationError): string {
  return e.message || FALLBACK[e.kind] || 'This value is not valid.';
}

const INPUT_CLASS =
  'w-full rounded-field border bg-white px-3 py-2.5 text-[15px] text-ink placeholder:text-muted/60 disabled:bg-brand-soft/40';

function borderFor(hasErrors: boolean): string {
  return hasErrors ? 'border-danger' : 'border-line';
}

/** The error list, or the hint when there is nothing wrong. */
function Messages({ id, errors, hint }: { id: string; errors: ValidationError[]; hint?: string }) {
  if (errors.length) {
    return (
      <p id={`${id}-error`} className="text-sm font-medium text-danger">
        {errors.map((e) => (
          <span key={e.kind} className="block">
            {errorText(e)}
          </span>
        ))}
      </p>
    );
  }
  if (hint) {
    return (
      <p id={`${id}-hint`} className="text-sm text-muted">
        {hint}
      </p>
    );
  }
  return null;
}

export interface TextFieldProps {
  field: Field;
  label: string;
  /**
   * `date` and `datetime-local` give the browser's own picker, and their value
   * is already the shape the API wants (`2026-03-01`, `2026-03-01T08:00`), so
   * nothing has to be reformatted. The rules still run: a browser that falls
   * back to a text box will happily hand over `2026-02-31`.
   */
  type?: 'text' | 'email' | 'password' | 'tel' | 'number' | 'date' | 'datetime-local';
  placeholder?: string;
  hint?: string;
  autoComplete?: string;
  inputMode?: 'text' | 'tel' | 'email' | 'numeric' | 'decimal' | 'url' | 'search';
  /**
   * The bounds the browser enforces, for a date or a number. Giving a season's
   * end date `min={startsOn}` greys out the days before it in the picker, which
   * prevents the mistake instead of reporting it.
   */
  min?: string;
  max?: string;
  disabled?: boolean;
  /** Adds an eye button to a password input, to check what was typed. */
  revealable?: boolean;
}

function EyeIcon({ off }: { off: boolean }) {
  return (
    <svg
      aria-hidden="true"
      viewBox="0 0 24 24"
      className="size-5"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12Z" />
      <circle cx="12" cy="12" r="3" />
      {off ? <path d="M3 3l18 18" /> : null}
    </svg>
  );
}

/**
 * A labelled text input bound to a form field.
 *
 * Errors appear once the field has been touched, so a blank form does not greet
 * the user in red, and they are tied to the input with aria-describedby.
 */
export function TextField({
  field,
  label,
  type = 'text',
  placeholder = '',
  hint,
  autoComplete = 'off',
  inputMode,
  min,
  max,
  disabled,
  revealable,
}: TextFieldProps) {
  const [revealed, setRevealed] = useState(false);
  const canReveal = revealable && type === 'password';
  const id = `f-${field.name}`;
  const invalid = field.errors.length > 0;
  const describedBy = invalid ? `${id}-error` : hint ? `${id}-hint` : undefined;

  return (
    <div className="flex flex-col gap-1.5">
      <label htmlFor={id} className="text-sm font-semibold text-ink">
        {label}{' '}
        {!field.required ? <span className="font-normal text-muted">(optional)</span> : null}
      </label>
      <div className="relative">
        <input
          id={id}
          name={field.name}
          type={canReveal && revealed ? 'text' : type}
          value={field.value}
          placeholder={placeholder}
          autoComplete={autoComplete}
          inputMode={inputMode}
          min={min}
          max={max}
          disabled={disabled}
          aria-invalid={invalid ? true : undefined}
          aria-describedby={describedBy}
          className={`${INPUT_CLASS} ${borderFor(invalid)} ${canReveal ? 'pr-12' : ''}`}
          onChange={(e) => field.setValue(e.target.value)}
          onBlur={field.onBlur}
        />
        {canReveal ? (
          <button
            type="button"
            className="absolute inset-y-0 right-0 flex w-11 items-center justify-center rounded-field text-muted hover:text-ink"
            aria-label="Show password"
            aria-pressed={revealed}
            aria-controls={id}
            disabled={disabled}
            onClick={() => setRevealed((r) => !r)}
          >
            <EyeIcon off={revealed} />
          </button>
        ) : null}
      </div>
      <Messages id={id} errors={field.errors} hint={hint} />
    </div>
  );
}

export interface Option {
  value: string;
  label: string;
}

export interface OptionGroup {
  label: string;
  options: Option[];
}

/**
 * A labelled select bound to a form field. A short list is the browser's dropdown and a long one can
 * be searched (see `Select`), so a form never needs to say which. Long lists can also be split into
 * labelled groups.
 */
export function SelectField({
  field,
  label,
  options = [],
  groups = [],
  placeholder,
  hint,
}: {
  field: Field;
  label: string;
  options?: Option[];
  groups?: OptionGroup[];
  placeholder?: string;
  hint?: string;
}) {
  const id = `f-${field.name}`;
  const invalid = field.errors.length > 0;

  return (
    <div className="flex flex-col gap-1.5">
      <label htmlFor={id} className="text-sm font-semibold text-ink">
        {label}
      </label>
      <Select
        id={id}
        name={field.name}
        value={field.value}
        onChange={field.setValue}
        onBlur={field.onBlur}
        options={options}
        groups={groups}
        placeholder={placeholder}
        aria-invalid={invalid ? true : undefined}
        aria-describedby={invalid ? `${id}-error` : undefined}
        className={`${INPUT_CLASS} ${borderFor(invalid)}`}
      />
      <Messages id={id} errors={field.errors} hint={hint} />
    </div>
  );
}
