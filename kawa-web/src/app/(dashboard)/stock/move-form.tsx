'use client';

import { useRef, useState } from 'react';

import { Button } from '@/components/ui/button';
import { TextField } from '@/components/ui/fields';
import { Banner, Card } from '@/components/ui/layout';
import { Select } from '@/components/ui/select';
import { api } from '@/lib/api';
import { required, useForm } from '@/lib/form';
import {
  COFFEE_FORMS,
  labelFor,
  type StationBuyer,
  type CoffeeForm,
  type Facility,
  type Grade,
  type StockCarrier,
} from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { KG_INPUT, carrierLabel } from '@/lib/stock';

const OTHER = '__other';
const TYPED = '__typed'; // a carrier or buyer typed in, who has no account and no record here
/** Where coffee taken in by hand usually comes from; anything else is typed. */
const ORIGINS = ['Returned from the mill', 'Own drying'];
const FIELD = 'rounded-field border border-line bg-white px-3 py-2 text-[15px] text-ink';

interface Line {
  key: number;
  grade_id: string;
  coffee_form: CoffeeForm;
  kg: string;
  sacks: string;
}

interface HeldLine {
  grade_id: string | null;
  grade_name: string | null;
  /** A CoffeeForm, as the stock and dry mill reads send it: plain text. */
  coffee_form: string;
  kg: string;
}

const blank = (key: number): Line => ({
  key,
  grade_id: '',
  coffee_form: 'dry_parchment',
  kg: '',
  sacks: '',
});

/**
 * Sending coffee out of the station, or taking some in by hand. Out is a transfer to
 * one of the cooperative's own dry mills, warehouses or offices (or somewhere else,
 * named), or a sale to a buyer (priced afterwards by the sales manager); in says where the
 * coffee came from. Each line is a grade and coffee type with its kilos and the sacks
 * they are in.
 *
 * The request carries an id made here and kept until it succeeds, so pressing
 * the button again after a lost answer sends nothing twice.
 */
export function MoveForm({
  mode,
  facilityId,
  destinations,
  grades,
  carriers,
  sellFrom,
  onClose,
  onDone,
}: {
  mode: 'out' | 'in';
  facilityId: string;
  /** The cooperative's own places coffee can go to. */
  destinations: Facility[];
  grades: Grade[];
  /** Who can carry it out: registered transporters, and people typed in before. None needs an account. */
  carriers: StockCarrier[];
  /**
   * What a dry mill holds. Given, the form only sells, and offers these lines: its parchment and its
   * green coffee by screen. A station sends out its dried categories, or sells them.
   */
  sellFrom?: HeldLine[];
  onClose: () => void;
  onDone: (message: string) => void;
}) {
  const [lines, setLines] = useState<Line[]>([blank(1)]);
  const [purpose, setPurpose] = useState<'transfer' | 'sale'>(sellFrom ? 'sale' : 'transfer');
  const [carrier, setCarrier] = useState(''); // '', a carrier's index in the list, or TYPED
  const [typed, setTyped] = useState({ name: '', phone: '', plate: '' });
  const [buyerChoice, setBuyerChoice] = useState(''); // a buyer's name from the list, or TYPED
  const [buyerContact, setBuyerContact] = useState('');
  const [origin, setOrigin] = useState(''); // one of ORIGINS, or OTHER to type it
  const [originProblem, setOriginProblem] = useState('');

  // Buyers sold to before, from the moment a sale was asked for. Nothing here needs the permission to
  // see what a buyer owes.
  const buyers = useResource<StationBuyer[]>(
    () =>
      mode === 'out'
        ? api.items<StationBuyer>('/stock/buyers', { facility_id: facilityId })
        : Promise.resolve([]),
    [],
    [mode, facilityId],
  );
  const chosenBuyer = buyers.value.find((b) => b.name === buyerChoice);
  const [savingBuyer, setSavingBuyer] = useState(false);

  /** Saves the typed buyer now, with no sale, so they are on the list from here on, and chooses them. */
  async function saveBuyer(name: string) {
    setFailure('');
    if (name.trim() === '') {
      setFailure("Type the buyer's name first.");
      return;
    }
    setSavingBuyer(true);
    try {
      const saved = await api.post<StationBuyer>('/stock/buyers', {
        facility_id: facilityId,
        name: name.trim(),
        ...(buyerContact.trim() ? { contact: buyerContact.trim() } : {}),
      });
      buyers.reload();
      setBuyerChoice(saved.name);
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setSavingBuyer(false);
    }
  }
  const [failure, setFailure] = useState('');
  const nextKey = useRef(2);
  const requestId = useRef<string>(crypto.randomUUID());

  const form = useForm({
    initial: { destination: '', other: '', buyer: '', reference: '', note: '' },
    rules: {
      destination:
        mode === 'out' && purpose === 'transfer' ? [required('Choose where it goes.')] : [],
      buyer:
        mode === 'out' && purpose === 'sale' && buyerChoice === TYPED
          ? [required('Name who it is sold to.')]
          : [],
      note: mode === 'in' && origin === OTHER ? [required('Say where it came from.')] : [],
    },
    onSubmit: async (v) => {
      setFailure('');
      setOriginProblem('');
      if (mode === 'out' && purpose === 'sale' && buyerChoice === '') {
        setFailure('Choose who it is sold to, or choose that the buyer is not listed.');
        return;
      }
      const soldTo = buyerChoice === TYPED ? v.buyer.trim() : buyerChoice;
      const from = origin === OTHER ? v.note.trim() : origin;
      if (mode === 'in' && from === '') {
        setOriginProblem('Say where the coffee came from.');
        return;
      }
      const noteText = mode === 'in' ? from : v.note.trim();
      if (
        mode === 'out' &&
        purpose === 'transfer' &&
        v.destination === OTHER &&
        v.other.trim() === ''
      ) {
        return { kind: 'required', message: 'Name the place it goes.', field: 'other' as const };
      }
      const used = lines.filter((l) => l.kg.trim() !== '' || l.sacks.trim() !== '');
      if (used.length === 0) {
        setFailure('Give the kilos of at least one line.');
        return;
      }
      const bad = used.findIndex(
        (l) =>
          !KG_INPUT.test(l.kg.trim()) ||
          Number(l.kg) <= 0 ||
          (l.sacks.trim() !== '' && !/^\d{1,6}$/.test(l.sacks.trim())),
      );
      if (bad >= 0) {
        setFailure(`Line ${bad + 1}: kilos like 200 or 62.5, and a whole number of sacks.`);
        return;
      }
      const sale = mode === 'out' && purpose === 'sale';
      const repeated =
        mode === 'out'
          ? used.findIndex(
              (l, i) => l.grade_id !== '' && used.findIndex((o) => o.grade_id === l.grade_id) !== i,
            )
          : -1;
      if (repeated >= 0) {
        setFailure(
          `Line ${repeated + 1}: this category is already on another line. Put its kilos on one line.`,
        );
        return;
      }
      const noGrade = mode === 'out' ? used.findIndex((l) => l.grade_id === '') : -1;
      if (noGrade >= 0) {
        setFailure(`Line ${noGrade + 1}: choose the category (A1, A2 …) to send out.`);
        return;
      }
      if (mode === 'out' && carrier === TYPED && typed.name.trim() === '') {
        setFailure('Name who carries it, or choose not to record a carrier.');
        return;
      }
      const picked = carrier !== '' && carrier !== TYPED ? carriers[Number(carrier)] : undefined;
      const carrierFields =
        mode !== 'out'
          ? {}
          : picked?.transporter_id
            ? { transporter_id: picked.transporter_id }
            : picked
              ? {
                  carrier_name: picked.name,
                  ...(picked.phone ? { carrier_phone: picked.phone } : {}),
                  ...(picked.plate ? { carrier_plate: picked.plate } : {}),
                }
              : carrier === TYPED
                ? {
                    carrier_name: typed.name.trim(),
                    ...(typed.phone.trim() ? { carrier_phone: typed.phone.trim() } : {}),
                    ...(typed.plate.trim() ? { carrier_plate: typed.plate.trim() } : {}),
                  }
                : {};
      try {
        await api.post(mode === 'out' ? '/stock/out' : '/stock/in', {
          id: requestId.current,
          facility_id: facilityId,
          ...(mode === 'out'
            ? sale
              ? {
                  purpose: 'sale',
                  buyer: soldTo,
                  ...(buyerChoice === TYPED && buyerContact.trim()
                    ? { buyer_contact: buyerContact.trim() }
                    : {}),
                }
              : v.destination === OTHER
                ? { purpose: 'transfer', destination_other: v.other.trim() }
                : { purpose: 'transfer', destination_facility_id: v.destination }
            : {}),
          ...carrierFields,
          reference: v.reference.trim(),
          note: noteText,
          lines: used.map((l) => ({
            ...(l.grade_id ? { grade_id: l.grade_id } : {}),
            coffee_form: l.coffee_form,
            kg: l.kg.trim(),
            sacks: l.sacks.trim() === '' ? 0 : Number(l.sacks),
          })),
        });
        const kg = used.reduce((n, l) => n + Number(l.kg), 0);
        onDone(
          sale
            ? `Sale of ${kg.toLocaleString('en-US')} kg to ${soldTo} sent for approval. The sales manager sets the price afterwards.`
            : mode === 'out'
              ? `Send-out of ${kg.toLocaleString('en-US')} kg sent for approval. It leaves the books when it is approved.`
              : `Took in ${kg.toLocaleString('en-US')} kg.`,
        );
        return;
      } catch (e) {
        setFailure(errorMessage(e));
        return;
      }
    },
  });

  const set = (key: number, patch: Partial<Line>) =>
    setLines((ls) => ls.map((l) => (l.key === key ? { ...l, ...patch } : l)));
  const dest = form.field('destination');

  return (
    <Card
      heading={
        mode === 'out'
          ? purpose === 'sale'
            ? 'Sell coffee'
            : 'Send coffee out'
          : 'Take coffee in by hand'
      }
    >
      <form onSubmit={form.submit} className="flex max-w-3xl flex-col gap-4" noValidate>
        {mode === 'out' && !sellFrom ? (
          <div className="flex gap-2" role="group" aria-label="What is it for">
            <Button
              size="sm"
              variant={purpose === 'transfer' ? 'primary' : 'ghost'}
              onPress={() => setPurpose('transfer')}
            >
              Transfer to dry mill
              <span className="sr-only">{purpose === 'transfer' ? ' (selected)' : ''}</span>
            </Button>
            <Button
              size="sm"
              variant={purpose === 'sale' ? 'primary' : 'ghost'}
              onPress={() => setPurpose('sale')}
            >
              Sale to a buyer
              <span className="sr-only">{purpose === 'sale' ? ' (selected)' : ''}</span>
            </Button>
          </div>
        ) : null}
        {mode === 'out' && purpose === 'sale' ? (
          <div className="flex flex-col gap-3">
            <div className="flex flex-col gap-1.5">
              <label htmlFor="f-buyer-choice" className="text-sm font-semibold text-ink">
                Sold to
              </label>
              <Select
                id="f-buyer-choice"
                value={buyerChoice}
                className={`${FIELD} w-full`}
                onChange={setBuyerChoice}
                placeholder="Choose a buyer…"
                search
                options={[
                  ...buyers.value.map((b) => ({
                    value: b.name,
                    label: b.name,
                    ...(b.contact ? { hint: b.contact } : {}),
                  })),
                  { value: TYPED, label: 'Not listed, type their details…' },
                ]}
              />
            </div>
            {chosenBuyer?.contact ? (
              <p className="text-xs text-muted">Contact: {chosenBuyer.contact}</p>
            ) : null}
            {buyerChoice === TYPED ? (
              <div className="grid gap-4 sm:grid-cols-2">
                <TextField
                  field={form.field('buyer')}
                  label="Buyer's name"
                  placeholder="Buyer or exporter name"
                />
                <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
                  Phone or email (optional)
                  <input
                    value={buyerContact}
                    className={FIELD}
                    onChange={(e) => setBuyerContact(e.target.value)}
                  />
                </label>
                <div className="sm:col-span-2">
                  <Button
                    size="sm"
                    variant="secondary"
                    busy={savingBuyer}
                    onPress={() => void saveBuyer(form.field('buyer').value)}
                  >
                    Save this buyer
                  </Button>
                  <span className="ml-3 text-xs text-muted">
                    Saves them for next time, without a sale. A sale to them saves them too.
                  </span>
                </div>
              </div>
            ) : null}
          </div>
        ) : null}
        {mode === 'out' && purpose === 'transfer' ? (
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="flex flex-col gap-1.5">
              <label htmlFor="f-destination" className="text-sm font-semibold text-ink">
                Dry mill
              </label>
              <Select
                id="f-destination"
                value={dest.value}
                aria-invalid={dest.errors.length > 0 ? true : undefined}
                className={`${FIELD} w-full`}
                onChange={dest.setValue}
                onBlur={dest.onBlur}
                placeholder="Choose…"
                options={[
                  ...destinations.map((d) => ({ value: d.id, label: d.name })),
                  { value: OTHER, label: 'Somewhere else…' },
                ]}
              />
              {dest.errors.length > 0 ? (
                <p className="text-sm text-danger" role="alert">
                  Choose where it goes.
                </p>
              ) : null}
            </div>
            {dest.value === OTHER ? (
              <TextField
                field={form.field('other')}
                label="Name the place"
                placeholder="Buyer or mill name"
              />
            ) : null}
          </div>
        ) : mode === 'in' ? (
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="flex flex-col gap-1.5">
              <label htmlFor="f-origin" className="text-sm font-semibold text-ink">
                Where it came from
              </label>
              <Select
                id="f-origin"
                value={origin}
                className={`${FIELD} w-full`}
                aria-invalid={originProblem ? true : undefined}
                onChange={setOrigin}
                placeholder="Choose…"
                options={[
                  ...ORIGINS.map((o) => ({ value: o, label: o })),
                  { value: OTHER, label: 'Somewhere else, type it…' },
                ]}
              />
              {originProblem ? (
                <p className="text-sm text-danger" role="alert">
                  {originProblem}
                </p>
              ) : null}
            </div>
            {origin === OTHER ? (
              <TextField
                field={form.field('note')}
                label="Where from"
                placeholder="Name the place or the person"
              />
            ) : null}
          </div>
        ) : null}

        {mode === 'out' ? (
          <div className="flex flex-col gap-3">
            <div className="flex flex-col gap-1.5">
              <label htmlFor="f-carrier" className="text-sm font-semibold text-ink">
                Who carries it (optional)
              </label>
              <Select
                id="f-carrier"
                value={carrier}
                className={`${FIELD} w-full`}
                onChange={setCarrier}
                placeholder="Not recorded"
                search
                options={[
                  ...carriers.map((c, i) => ({ value: String(i), label: carrierLabel(c) })),
                  { value: TYPED, label: 'Someone else, type their details…' },
                ]}
              />
              <p className="text-xs text-muted">
                They do not need an account here: only their name, and perhaps a phone and plate,
                are kept with the movement.
              </p>
            </div>
            {carrier === TYPED ? (
              <div className="grid gap-3 sm:grid-cols-3">
                <label className="flex flex-col gap-1 text-xs font-semibold text-muted">
                  Name
                  <input
                    value={typed.name}
                    className={FIELD}
                    aria-label="Carrier name"
                    onChange={(e) => setTyped({ ...typed, name: e.target.value })}
                  />
                </label>
                <label className="flex flex-col gap-1 text-xs font-semibold text-muted">
                  Phone
                  <input
                    value={typed.phone}
                    inputMode="tel"
                    className={FIELD}
                    aria-label="Carrier phone"
                    onChange={(e) => setTyped({ ...typed, phone: e.target.value })}
                  />
                </label>
                <label className="flex flex-col gap-1 text-xs font-semibold text-muted">
                  Plate
                  <input
                    value={typed.plate}
                    className={FIELD}
                    aria-label="Carrier plate"
                    onChange={(e) => setTyped({ ...typed, plate: e.target.value })}
                  />
                </label>
              </div>
            ) : null}
          </div>
        ) : null}

        <fieldset className="flex flex-col gap-3 border-0 p-0">
          <legend className="mb-1 text-sm font-semibold text-ink">Coffee</legend>
          {lines.map((l, i) => (
            <div key={l.key} className="flex flex-col gap-1">
              <div
                className={`grid gap-2 sm:items-end ${mode === 'out' ? (purpose === 'sale' ? 'sm:grid-cols-[1.2fr_0.8fr_0.7fr_auto]' : 'sm:grid-cols-[1.2fr_0.8fr_0.7fr_auto]') : 'sm:grid-cols-[1.2fr_1fr_0.8fr_0.7fr_auto]'}`}
              >
                <label className="flex flex-col gap-1 text-xs font-semibold text-muted">
                  {sellFrom ? 'Coffee' : 'Grade'}
                  <Select
                    value={l.grade_id}
                    className={`${FIELD} w-full`}
                    aria-label={`Grade, line ${i + 1}`}
                    onChange={(grade_id) => {
                      const held = sellFrom?.find((h) => h.grade_id === grade_id);
                      set(l.key, {
                        grade_id,
                        ...(held ? { coffee_form: held.coffee_form as CoffeeForm } : {}),
                      });
                    }}
                    placeholder={
                      sellFrom
                        ? 'Choose the coffee'
                        : mode === 'out'
                          ? 'Choose a category'
                          : 'No grade'
                    }
                    options={(sellFrom
                      ? sellFrom
                          .filter((h) => h.grade_id !== null && Number(h.kg) > 0)
                          .map((h) => ({
                            id: h.grade_id!,
                            name: `${h.grade_name ?? ''} · ${labelFor(COFFEE_FORMS, h.coffee_form as CoffeeForm).toLowerCase()} (${Number(h.kg).toLocaleString('en-US')} kg held)`,
                          }))
                      : grades.filter(
                          (g) =>
                            g.status === 'active' &&
                            (mode !== 'out' || g.coffee_form === 'dry_parchment'),
                        )
                    )
                      .filter(
                        (g) =>
                          !(
                            mode === 'out' &&
                            lines.some((o) => o.key !== l.key && o.grade_id === g.id)
                          ),
                      )
                      .map((g) => ({ value: g.id, label: g.name }))}
                  />
                </label>
                {mode === 'out' ? null : (
                  <label className="flex flex-col gap-1 text-xs font-semibold text-muted">
                    Coffee type
                    <select
                      value={l.coffee_form}
                      className={FIELD}
                      aria-label={`Coffee type, line ${i + 1}`}
                      onChange={(e) => set(l.key, { coffee_form: e.target.value as CoffeeForm })}
                    >
                      {COFFEE_FORMS.map((f) => (
                        <option key={f.value} value={f.value}>
                          {f.label}
                        </option>
                      ))}
                    </select>
                  </label>
                )}
                <label className="flex flex-col gap-1 text-xs font-semibold text-muted">
                  Kilos
                  <input
                    value={l.kg}
                    inputMode="decimal"
                    className={FIELD}
                    aria-label={`Kilos, line ${i + 1}`}
                    placeholder="200"
                    onChange={(e) => set(l.key, { kg: e.target.value })}
                  />
                </label>
                <label className="flex flex-col gap-1 text-xs font-semibold text-muted">
                  Sacks
                  <input
                    value={l.sacks}
                    inputMode="numeric"
                    className={FIELD}
                    aria-label={`Sacks, line ${i + 1}`}
                    placeholder="2"
                    onChange={(e) => set(l.key, { sacks: e.target.value })}
                  />
                </label>
                {lines.length > 1 ? (
                  <Button
                    size="sm"
                    variant="ghost"
                    onPress={() => setLines((ls) => ls.filter((x) => x.key !== l.key))}
                  >
                    Remove<span className="sr-only"> line {i + 1}</span>
                  </Button>
                ) : (
                  <span />
                )}
              </div>
            </div>
          ))}
          <div>
            <Button
              size="sm"
              variant="ghost"
              onPress={() => setLines((ls) => [...ls, blank(nextKey.current++)])}
            >
              Add a line
            </Button>
          </div>
        </fieldset>

        {mode === 'out' && purpose === 'sale' ? (
          <p className="text-sm text-muted">
            No price is entered here: the sales manager sets it once the sale is approved.
          </p>
        ) : null}
        <div className="grid gap-4 sm:grid-cols-2">
          <TextField
            field={form.field('reference')}
            label="Reference (optional)"
            placeholder={
              purpose === 'sale' && mode === 'out'
                ? 'Contract or invoice number'
                : 'Slip or note number'
            }
          />
          {mode === 'out' ? <TextField field={form.field('note')} label="Note (optional)" /> : null}
        </div>

        {failure ? <Banner kind="danger">{failure}</Banner> : null}
        <div className="flex gap-2">
          <Button type="submit" busy={form.submitting}>
            {mode === 'out' ? (purpose === 'sale' ? 'Record the sale' : 'Send out') : 'Take in'}
          </Button>
          <Button variant="ghost" onPress={onClose}>
            Cancel
          </Button>
        </div>
      </form>
    </Card>
  );
}
