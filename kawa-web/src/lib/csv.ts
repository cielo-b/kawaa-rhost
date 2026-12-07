/** Spreadsheet files, written here because a table of text needs no library. */

/**
 * Text that a spreadsheet would run as a formula is kept as text: a name typed by somebody else must
 * not become one on the reader's machine. Plain numbers, negative ones included, are left alone.
 */
function cell(value: string): string {
  const safe = /^[=+\-@\t\r]/.test(value) && !/^-?\d+(\.\d+)?$/.test(value) ? `'${value}` : value;
  return /[",\r\n]/.test(safe) ? `"${safe.replaceAll('"', '""')}"` : safe;
}

export const toCsv = (rows: string[][]) => rows.map((r) => r.map(cell).join(',')).join('\r\n');

/** A file name from words, safe on any system. */
export const fileName = (...parts: string[]) =>
  `${parts
    .join(' ')
    .toLowerCase()
    .replace(/[^\p{L}\p{N}]+/gu, '-')
    .replace(/^-+|-+$/g, '')}.csv`;

/** Hands the rows to the browser as a CSV file. The leading mark makes Excel read it as UTF-8. */
export function downloadCsv(name: string, rows: string[][]): void {
  const url = URL.createObjectURL(new Blob(['﻿', toCsv(rows)], { type: 'text/csv' }));
  const link = document.createElement('a');
  link.href = url;
  link.download = name;
  link.click();
  URL.revokeObjectURL(url);
}
