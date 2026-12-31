/**
 * The line formulas of the estimate slip, on screen as the server computes them. Weights, percentages
 * and rupees are decimal strings and are worked out in scaled whole numbers (BigInt), never in
 * floating point. Each line is rounded once, half away from zero; totals add the rounded lines.
 */
export type LabourType = 'per_gram' | 'fine' | 'percent' | 'fixed';
export type Metal = 'gold' | 'silver';

export interface MathLine {
  metal: Metal;
  pieces: string;
  gross_weight_g: string;
  net_weight_g: string;
  touch: string;
  wastage_pct: string;
  labour_type: LabourType;
  labour_value: string;
}

export interface LineResult {
  fine_g: string;
  labour_rs: string;
}

export interface Totals {
  gross_weight_g: string;
  net_weight_g: string;
  pieces: number;
  fine_gold_g: string;
  fine_silver_g: string;
  labour_rs: string;
}

/** Decimals a labour value may have: rupee types 2, gram and percent types 3. */
export function labourPlaces(type: LabourType): number {
  return type === 'per_gram' || type === 'fixed' ? 2 : 3;
}

/**
 * "12.5" with 3 places -> 12500n. Null for anything that is not a plain non-negative number, or that
 * has more decimals than allowed.
 */
export function parseScaled(text: string, places: number): bigint | null {
  const m = /^(\d*)(?:\.(\d*))?$/.exec(text.trim());
  if (!m || !(m[1] || m[2])) return null;
  const frac = m[2] ?? '';
  if (frac.length > places) return null;
  return BigInt((m[1] || '0') + frac.padEnd(places, '0'));
}

/** 12500n with 3 places -> "12.500". The value is never negative. */
export function formatScaled(value: bigint, places: number): string {
  const s = value.toString().padStart(places + 1, '0');
  return places ? `${s.slice(0, -places)}.${s.slice(-places)}` : s;
}

/** "91.600" -> "91.6", "100.000" -> "100": a saved value as staff would type it. */
export function trimZeros(text: string): string {
  return text.includes('.') ? text.replace(/0+$/, '').replace(/\.$/, '') : text;
}

/** The API writes "94.6"; screens show a fixed number of places: "94.600". */
export function padPlaces(text: string, places: number): string {
  const v = parseScaled(text, places);
  return v === null ? text : formatScaled(v, places);
}

/** Half away from zero, for non-negative numbers. */
function divRound(a: bigint, b: bigint): bigint {
  return (a * 2n + b) / (b * 2n);
}

/** An empty box is 0 (wastage and labour). */
function orZero(text: string, places: number): bigint | null {
  return text.trim() ? parseScaled(text, places) : 0n;
}

/** Fine in mg and labour in paise, or null while a number is missing or unreadable. */
function lineAmounts(l: MathLine): { fine: bigint; labour: bigint } | null {
  const net = parseScaled(l.net_weight_g, 3);
  const touch = parseScaled(l.touch, 3);
  const wastage = orZero(l.wastage_pct, 3);
  const value = orZero(l.labour_value, labourPlaces(l.labour_type));
  if (net === null || touch === null || wastage === null || value === null) return null;
  // mg of net x thousandths of a percent: 100,000 of these make 1 mg of fine
  const perMg = 100_000n;
  let pct = touch + wastage;
  if (l.labour_type === 'percent') pct += value;
  let fine = net * pct;
  if (l.labour_type === 'fine') fine += value * perMg;
  let labour = 0n;
  // mg of net x paise per gram: 1,000 of these make 1 paisa
  if (l.labour_type === 'per_gram') labour = divRound(net * value, 1000n);
  if (l.labour_type === 'fixed') labour = value;
  return { fine: divRound(fine, perMg), labour };
}

export function computeLine(l: MathLine): LineResult | null {
  const a = lineAmounts(l);
  return a && { fine_g: formatScaled(a.fine, 3), labour_rs: formatScaled(a.labour, 2) };
}

export function computeTotals(lines: MathLine[]): Totals {
  let gross = 0n;
  let net = 0n;
  let gold = 0n;
  let silver = 0n;
  let labour = 0n;
  let pieces = 0;
  for (const l of lines) {
    gross += parseScaled(l.gross_weight_g, 3) ?? 0n;
    net += parseScaled(l.net_weight_g, 3) ?? 0n;
    pieces += Number(parseScaled(l.pieces, 0) ?? 0n);
    const a = lineAmounts(l);
    if (!a) continue;
    if (l.metal === 'silver') silver += a.fine;
    else gold += a.fine;
    labour += a.labour;
  }
  return {
    gross_weight_g: formatScaled(gross, 3),
    net_weight_g: formatScaled(net, 3),
    pieces,
    fine_gold_g: formatScaled(gold, 3),
    fine_silver_g: formatScaled(silver, 3),
    labour_rs: formatScaled(labour, 2),
  };
}
