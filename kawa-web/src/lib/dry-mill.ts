/** The arithmetic of the dry mill's forms, in whole grams so that sums come out exactly. */

/** Kilos as typed, in grams; null unless it is a weight with at most three decimals. */
export function grams(kg: string): number | null {
  const t = kg.trim();
  if (!/^\d+(\.\d{1,3})?$/.test(t)) return null;
  return Math.round(Number(t) * 1000);
}

/** Green out of each hundred kilos of parchment, to one decimal; null before there is any input. */
export function outturn(inputKg: number, outputKg: number): string | null {
  return inputKg > 0 ? `${((outputKg / inputKg) * 100).toFixed(1)}%` : null;
}

/** The mill's stock split into what waits to be milled and what has come out, with totals in kilos. */
export function millHoldings<T extends { coffee_form: string; kg: string }>(stock: T[]) {
  const of = (form: string) => stock.filter((l) => l.coffee_form === form);
  const total = (list: T[]) => list.reduce((g, l) => g + Math.round(Number(l.kg) * 1000), 0) / 1000;
  const parchment = of('dry_parchment');
  const green = of('green');
  const other = stock.filter((l) => l.coffee_form !== 'dry_parchment' && l.coffee_form !== 'green');
  return { parchment, green, other, parchmentKg: total(parchment), greenKg: total(green) };
}

/** Out-turn over several millings together, weighted by what each put in; null without any. */
export function overallOutturn(
  documents: { kind: string; input_kg: string; output_kg: string; cancelled_at?: string | null }[],
): string | null {
  const millings = documents.filter((d) => d.kind === 'milling' && !d.cancelled_at);
  return outturn(
    millings.reduce((n, d) => n + Number(d.input_kg), 0),
    millings.reduce((n, d) => n + Number(d.output_kg), 0),
  );
}

/** How a record turned out: the out-turn of a milling, or what a receipt was short or over. */
export function documentResult(d: { kind: string; input_kg: string; output_kg: string }) {
  if (d.kind === 'milling') {
    return {
      text: `Out-turn ${outturn(Number(d.input_kg), Number(d.output_kg)) ?? '—'}`,
      short: false,
    };
  }
  const missing = Math.round((Number(d.input_kg) - Number(d.output_kg)) * 1000) / 1000;
  if (missing === 0) return { text: 'All arrived', short: false };
  const amount = Math.abs(missing).toLocaleString('en-US', { maximumFractionDigits: 3 });
  return { text: `${amount} kg ${missing > 0 ? 'short' : 'over'}`, short: missing > 0 };
}

/** What is typed against each category or screen, by its key. */
export type Weighed = Record<string, { kg: string; sacks: string }>;

/**
 * The categories that were weighed, in the order listed; one left empty is left out. `problem` says
 * what is wrong, or is '' when the weights can be sent.
 */
export function weighedLines(keys: string[], weighed: Weighed) {
  const lines = keys.flatMap((key) => {
    const w = weighed[key];
    return w && (w.kg.trim() || w.sacks.trim())
      ? [{ key, kg: w.kg.trim(), sacks: w.sacks.trim() }]
      : [];
  });
  const problem =
    lines.length === 0
      ? 'Weigh at least one line.'
      : lines.some((l) => !grams(l.kg) || (l.sacks !== '' && !/^\d+$/.test(l.sacks)))
        ? 'Check the kilos and sacks.'
        : '';
  const totalKg = lines.reduce((n, l) => n + (grams(l.kg) ?? 0), 0) / 1000;
  return { lines: lines.map((l) => ({ ...l, sacks: Number(l.sacks || 0) })), totalKg, problem };
}
