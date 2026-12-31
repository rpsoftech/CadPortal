import { AbstractControl, FormControl, FormGroup, ValidationErrors } from '@angular/forms';
import {
  BillingDoc,
  BillingInput,
  BillingItem,
  BillingLine,
  BillingLineInput,
} from '../../core/billing-api';
import {
  LabourType,
  Metal,
  formatScaled,
  labourPlaces,
  parseScaled,
  trimZeros,
} from '../../core/billing-math';

export type LineForm = FormGroup<{
  design_code: FormControl<string>;
  item_name: FormControl<string>;
  category_id: FormControl<number | null>;
  pieces: FormControl<string>;
  purity: FormControl<string>;
  /** The one alloy the line's design is made in (empty: any). Not sent. */
  lock: FormControl<string>;
  metal: FormControl<Metal>;
  gross_weight_g: FormControl<string>;
  net_weight_g: FormControl<string>;
  touch: FormControl<string>;
  wastage_pct: FormControl<string>;
  labour_type: FormControl<LabourType>;
  labour_value: FormControl<string>;
}>;

/** A weight above 0 with at most 3 decimals. */
function weight(c: AbstractControl<string>): ValidationErrors | null {
  const v = parseScaled(c.value, 3);
  return v !== null && v > 0n ? null : { msg: 'Above 0, up to 3 decimals' };
}

function netWeight(c: AbstractControl<string>): ValidationErrors | null {
  const bad = weight(c);
  if (bad) return bad;
  const gross = parseScaled((c.parent as LineForm | null)?.controls.gross_weight_g.value ?? '', 3);
  return gross !== null && parseScaled(c.value, 3)! > gross ? { msg: 'More than gross' } : null;
}

function touch(c: AbstractControl<string>): ValidationErrors | null {
  const v = parseScaled(c.value, 3);
  return v !== null && v > 0n && v <= 100_000n ? null : { msg: 'Above 0, up to 100' };
}

function wastage(c: AbstractControl<string>): ValidationErrors | null {
  if (!c.value.trim()) return null;
  const v = parseScaled(c.value, 3);
  return v !== null && v <= 100_000n ? null : { msg: '0 to 100' };
}

function labour(c: AbstractControl<string>): ValidationErrors | null {
  if (!c.value.trim()) return null;
  const type = (c.parent as LineForm | null)?.controls.labour_type.value ?? 'per_gram';
  const places = labourPlaces(type);
  return parseScaled(c.value, places) !== null ? null : { msg: `Up to ${places} decimals` };
}

/**
 * One line's controls. A new line copies only the metal of the line above. Opening stock needs a
 * category and pieces; an item name may be left empty when a design or a category gives one.
 */
export function newLine(opening: boolean, metal: Metal, l?: BillingLine): LineForm {
  const text = (v: string, check?: (c: AbstractControl<string>) => ValidationErrors | null) =>
    new FormControl(v, { nonNullable: true, validators: check ? [check] : [] });
  const num = (v: string | undefined) => trimZeros(v ?? '');
  const g: LineForm = new FormGroup({
    design_code: text(l?.design_code ?? ''),
    item_name: text(l?.item_name ?? '', (c) => {
      const line = c.parent as LineForm | null;
      return opening || c.value.trim() || line?.controls.design_code.value
        ? null
        : { msg: 'Name the item' };
    }),
    category_id: new FormControl<number | null>(l?.category_id ?? null, {
      validators: opening ? [(c) => (c.value ? null : { msg: 'Pick a category' })] : [],
    }),
    pieces: text(l?.pieces ? String(l.pieces) : '', (c) => {
      if (!c.value.trim()) return opening ? { msg: 'Needed' } : null;
      const v = parseScaled(c.value, 0);
      return v !== null && v > 0n && v <= 1_000_000n ? null : { msg: 'A whole number' };
    }),
    purity: text(l?.purity ?? '', (c) => (c.value.trim().length > 20 ? { msg: 'Too long' } : null)),
    lock: text(''),
    metal: new FormControl<Metal>(l?.metal ?? metal, { nonNullable: true }),
    gross_weight_g: text(num(l?.gross_weight_g), weight),
    net_weight_g: text(num(l?.net_weight_g), netWeight),
    touch: text(num(l?.touch), touch),
    wastage_pct: text(num(l?.wastage_pct), wastage),
    labour_type: new FormControl<LabourType>(l?.labour_type ?? 'per_gram', { nonNullable: true }),
    labour_value: text(num(l?.labour_value), labour),
  });
  // Checks that read a second box run again when that box changes.
  const c = g.controls;
  c.gross_weight_g.valueChanges.subscribe(() => c.net_weight_g.updateValueAndValidity());
  c.labour_type.valueChanges.subscribe(() => c.labour_value.updateValueAndValidity());
  c.design_code.valueChanges.subscribe(() => c.item_name.updateValueAndValidity());
  c.net_weight_g.updateValueAndValidity();
  c.labour_value.updateValueAndValidity();
  c.item_name.updateValueAndValidity();
  return g;
}

/** A line nobody has typed in (left behind by Enter): not sent. Metal and labour type do not count. */
export function isBlank(g: LineForm): boolean {
  const v = g.getRawValue();
  const typed = [
    v.design_code,
    v.item_name,
    v.pieces,
    v.purity,
    v.gross_weight_g,
    v.net_weight_g,
    v.touch,
    v.wastage_pct,
    v.labour_value,
  ];
  return !v.category_id && !typed.some((s) => s.trim());
}

/** Puts a picked design on the line; a design made in one alloy sets and fixes the purity. */
export function applyDesign(g: LineForm, d: BillingItem): void {
  const c = g.controls;
  c.design_code.setValue(d.code);
  c.item_name.setValue(d.name || d.code);
  c.category_id.setValue(d.category_id);
  c.lock.setValue(d.locked_alloy);
  if (d.locked_alloy) c.purity.setValue(d.locked_alloy);
}

/** Staff typed over the item: the line is no longer that design. */
export function dropDesign(g: LineForm, opening: boolean): void {
  const c = g.controls;
  if (!c.design_code.value) return;
  c.design_code.setValue('');
  c.lock.setValue('');
  if (!opening) c.category_id.setValue(null);
}

/**
 * Whether the returned document holds what was entered, decimals compared by value. With a customer
 * the server fills the party itself, so only the customer is compared.
 */
export function sameAsSent(doc: BillingDoc, sent: BillingInput): boolean {
  const same = (a: unknown, b: unknown) => String(a ?? '') === String(b ?? '');
  // empty is 0; a number that cannot be read is never the same
  const number = (v: string) => parseScaled(v.trim() || '0', 3);
  const sameNumber = (a: string, b: string) => number(a) !== null && number(a) === number(b);
  if (sent.doc_date && !same(doc.doc_date, sent.doc_date)) return false;
  if (!same(doc.notes, sent.notes) || !same(doc.customer_id, sent.customer_id)) return false;
  if (
    !sent.customer_id &&
    (!same(doc.party_name, sent.party_name) || !same(doc.party_mobile, sent.party_mobile))
  )
    return false;
  const words = [
    'design_code',
    'item_name',
    'category_id',
    'pieces',
    'purity',
    'metal',
    'labour_type',
  ] as const;
  const numbers = [
    'gross_weight_g',
    'net_weight_g',
    'touch',
    'wastage_pct',
    'labour_value',
  ] as const;
  return (
    doc.lines.length === sent.lines.length &&
    sent.lines.every((s, i) => {
      const d = doc.lines[i];
      return words.every((k) => same(d[k], s[k])) && numbers.every((k) => sameNumber(d[k], s[k]));
    })
  );
}

/** What the server is sent; numbers in one plain form, never as floating point. */
export function lineInput(g: LineForm): BillingLineInput {
  const v = g.getRawValue();
  const dec = (s: string, places: number) => formatScaled(parseScaled(s, places) ?? 0n, places);
  return {
    design_code: v.design_code,
    item_name: v.item_name.trim(),
    category_id: v.category_id,
    pieces: v.pieces.trim() ? Number(v.pieces.trim()) : null,
    purity: v.purity.trim(),
    metal: v.metal,
    gross_weight_g: dec(v.gross_weight_g, 3),
    net_weight_g: dec(v.net_weight_g, 3),
    touch: dec(v.touch, 3),
    wastage_pct: dec(v.wastage_pct, 3),
    labour_type: v.labour_type,
    labour_value: dec(v.labour_value, labourPlaces(v.labour_type)),
  };
}
