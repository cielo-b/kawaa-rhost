'use client';

import { useState } from 'react';

/**
 * A small form hook, standing in for Angular's Signal Forms.
 *
 * It keeps the three behaviours the dashboard's screens rely on: validators
 * declared next to the field, errors held back until the user has left the
 * field (so a blank form does not greet them in red), and a submit action that
 * can hand back the errors the server blamed on individual fields.
 *
 * Values are strings throughout, because every input in this app is a text
 * field or a select. Anything else — the role rows, the site checkboxes — is
 * plain state in the page, which is clearer than bending it into a form tree.
 */

export interface ValidationError {
  /** Which rule failed. Shown fields fall back to a message by kind. */
  kind: string;
  message?: string;
}

/** A rule returns an error, or null when the value passes. */
export interface Rule {
  (value: string): ValidationError | null;
  kind: string;
}

function rule(kind: string, check: (value: string) => boolean, message?: string): Rule {
  const r = (value: string): ValidationError | null =>
    check(value) ? null : { kind, ...(message === undefined ? {} : { message }) };
  r.kind = kind;
  return r;
}

/**
 * The only rule that fires on an empty value. Every other rule passes on one,
 * so an optional field is not an error until it is filled in wrongly.
 */
export function required(message?: string): Rule {
  return rule('required', (v) => v.trim() !== '', message);
}

export function minLength(length: number, message?: string): Rule {
  return rule('minLength', (v) => v === '' || v.length >= length, message);
}

export function maxLength(length: number, message?: string): Rule {
  return rule('maxLength', (v) => v === '' || v.length <= length, message);
}

/** Deliberately loose: the API is the authority on what it will accept. */
export function email(message?: string): Rule {
  return rule('email', (v) => v === '' || /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(v.trim()), message);
}

export function pattern(re: RegExp, message?: string): Rule {
  return rule('pattern', (v) => v === '' || re.test(v), message);
}

/** An error the submit action blames on one field. */
export interface SubmitFieldError<K> {
  kind: string;
  message?: string;
  field: K;
}

export type SubmitResult<T> =
  void | SubmitFieldError<keyof T & string> | SubmitFieldError<keyof T & string>[];

export interface FormConfig<T extends Record<string, string>> {
  initial: T;
  /** The rules for each field; a field with none is always valid. */
  rules?: Partial<Record<keyof T & string, Rule[]>>;
  /**
   * Runs once the rules pass. Return nothing when it succeeded (the action
   * itself navigates), or the errors the server blamed on fields.
   */
  onSubmit: (values: T) => Promise<SubmitResult<T>>;
}

/** What a field component needs to render and report itself. */
export interface Field {
  name: string;
  value: string;
  /** Whether a `required` rule applies, so the label can say "(optional)". */
  required: boolean;
  /** The errors to show now; empty until the field has been touched. */
  errors: ValidationError[];
  setValue: (value: string) => void;
  onBlur: () => void;
}

export interface Form<T extends Record<string, string>> {
  values: T;
  field: (name: keyof T & string) => Field;
  submitting: boolean;
  /**
   * Shows the errors of just these fields and reports whether they all pass.
   * For multi-step forms, where each step checks its own fields before moving on.
   */
  validate: (names: (keyof T & string)[]) => boolean;
  /** Use as the <form> onSubmit handler. */
  submit: (event: { preventDefault: () => void }) => void;
}

export function useForm<T extends Record<string, string>>(config: FormConfig<T>): Form<T> {
  const [values, setValues] = useState<T>(config.initial);
  const [touched, setTouched] = useState<Partial<Record<string, boolean>>>({});
  const [serverErrors, setServerErrors] = useState<Partial<Record<string, ValidationError[]>>>({});
  const [submitting, setSubmitting] = useState(false);
  /** After a submit attempt every field shows its errors, as Angular's did. */
  const [attempted, setAttempted] = useState(false);

  /**
   * Nothing below is memoised on purpose. The rules and the submit action are
   * rebuilt by the caller on every render, so a cached copy would go stale;
   * and a `Field` is a fresh descriptor each time anyway.
   */
  const rulesFor = (name: string): Rule[] => config.rules?.[name as keyof T & string] ?? [];

  const ruleErrors = (name: string, value: string): ValidationError[] =>
    rulesFor(name)
      .map((r) => r(value))
      .filter((e): e is ValidationError => e !== null);

  const setValue = (name: string, value: string) => {
    setValues((previous) => ({ ...previous, [name]: value }));
    // Editing answers the server's objection, so it stops being shown.
    setServerErrors((previous) => {
      if (!previous[name]) return previous;
      const next = { ...previous };
      delete next[name];
      return next;
    });
  };

  const field = (name: keyof T & string): Field => {
    const value = values[name] ?? '';
    const shown = touched[name] === true || attempted;
    return {
      name,
      value,
      required: rulesFor(name).some((r) => r.kind === 'required'),
      errors: shown ? [...ruleErrors(name, value), ...(serverErrors[name] ?? [])] : [],
      setValue: (next: string) => setValue(name, next),
      onBlur: () => setTouched((previous) => ({ ...previous, [name]: true })),
    };
  };

  const validate = (names: (keyof T & string)[]): boolean => {
    setTouched((previous) => ({
      ...previous,
      ...Object.fromEntries(names.map((name) => [name, true])),
    }));
    return names.every((name) => ruleErrors(name, values[name] ?? '').length === 0);
  };

  const submit = (event: { preventDefault: () => void }) => {
    event.preventDefault();
    if (submitting) return;

    setAttempted(true);
    setTouched(Object.fromEntries(Object.keys(values).map((name) => [name, true])));
    setServerErrors({});

    // Nothing is sent while a rule still fails; the errors are now all shown.
    const invalid = Object.keys(values).some(
      (name) => ruleErrors(name, values[name] ?? '').length > 0,
    );
    if (invalid) return;

    setSubmitting(true);
    void config
      .onSubmit(values)
      .then((result) => {
        if (!result) return;
        const list = Array.isArray(result) ? result : [result];
        const grouped: Partial<Record<string, ValidationError[]>> = {};
        for (const { field: name, kind, message } of list) {
          const error: ValidationError = { kind, ...(message === undefined ? {} : { message }) };
          grouped[name] = [...(grouped[name] ?? []), error];
        }
        setServerErrors(grouped);
      })
      .finally(() => setSubmitting(false));
  };

  return { values, field, submitting, validate, submit };
}
