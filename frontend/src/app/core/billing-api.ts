import { HttpClient, HttpParams, HttpResponse } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, map } from 'rxjs';
import { LabourType, Metal, Totals } from './billing-math';

const BASE = '/api/v1/billing';

/** A bill, a purchase, or opening stock: one line format, one screen. */
export type BillingKind = 'sale' | 'purchase' | 'opening';
export const BILLING_KINDS: BillingKind[] = ['sale', 'purchase', 'opening'];
export const BILLING_KIND_LABEL: Record<BillingKind, string> = {
  sale: 'Bill',
  purchase: 'Purchase',
  opening: 'Opening stock',
};

export type BillingStatus = 'active' | 'cancelled';

/** Weights, percentages and rupees are decimal strings, as everywhere in this API. */
export interface BillingLineInput {
  design_code: string;
  item_name: string;
  category_id: number | null;
  pieces: number | null;
  purity: string;
  metal: Metal;
  gross_weight_g: string;
  net_weight_g: string;
  touch: string;
  wastage_pct: string;
  labour_type: LabourType;
  labour_value: string;
}

export interface BillingLine extends BillingLineInput {
  position: number;
  category_name: string;
  fine_g: string;
  labour_rs: string;
}

export interface BillingInput {
  doc_date?: string;
  customer_id?: number;
  party_name?: string;
  party_mobile?: string;
  notes: string;
  lines: BillingLineInput[];
}

export interface BillingRow {
  id: number;
  kind: BillingKind;
  number: string;
  doc_date: string;
  customer_id: number | null;
  party_name: string;
  party_mobile: string;
  notes: string;
  status: BillingStatus;
  created_by_name: string;
  created_at: string;
  updated_at: string;
  totals: Totals;
}

export interface BillingDoc extends BillingRow {
  lines: BillingLine[];
}

/** A design offered for the item box; locked_alloy is "" when any alloy may be used. */
export interface BillingItem {
  code: string;
  name: string;
  category_id: number | null;
  locked_alloy: string;
  /** Set when the search was exactly an earlier number of the design (an old printed tag). */
  earlier_code: string;
}

/** What is left of one item: opening stock + purchases - bills. */
export interface StockRow {
  design_code: string;
  item_name: string;
  metal: Metal;
  purity: string;
  pieces: number;
  /** Above 0: some lines gave no pieces, so the pieces cannot be trusted. */
  lines_without_pieces: number;
  gross_weight_g: string;
  net_weight_g: string;
  /** Net x (touch + wastage) / 100, without labour. */
  fine_g: string;
}

/** Whether a typed, scanned or saved code is this design's, by its number of today or an earlier one. */
export function isCodeOf(d: BillingItem, code: string): boolean {
  const c = code.toLowerCase();
  return d.code.toLowerCase() === c || (c !== '' && d.earlier_code.toLowerCase() === c);
}

/**
 * One key per new form, sent with every try to create it, so a repeat returns the document already
 * made. randomUUID is only there on https and localhost, hence the second way.
 */
export function newClientRef(): string {
  if (typeof crypto.randomUUID === 'function') return crypto.randomUUID();
  const b = crypto.getRandomValues(new Uint8Array(16));
  b[6] = (b[6] & 0x0f) | 0x40;
  b[8] = (b[8] & 0x3f) | 0x80;
  const h = Array.from(b, (x) => x.toString(16).padStart(2, '0')).join('');
  return `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20)}`;
}

@Injectable({ providedIn: 'root' })
export class BillingApi {
  private readonly http = inject(HttpClient);

  list(f: {
    kind: BillingKind;
    q: string;
    status: string;
    limit: number;
    offset: number;
  }): Observable<{ items: BillingRow[]; total: number }> {
    let params = new HttpParams().set('kind', f.kind).set('limit', f.limit).set('offset', f.offset);
    if (f.q) params = params.set('q', f.q);
    if (f.status) params = params.set('status', f.status);
    return this.http.get<BillingRow[]>(`${BASE}/docs`, { params, observe: 'response' }).pipe(
      map((r: HttpResponse<BillingRow[]>) => ({
        items: r.body ?? [],
        total: Number(r.headers.get('X-Total-Count') ?? 0),
      })),
    );
  }
  get(id: number): Observable<BillingDoc> {
    return this.http.get<BillingDoc>(`${BASE}/docs/${id}`);
  }
  create(body: BillingInput & { kind: BillingKind; client_ref: string }): Observable<BillingDoc> {
    return this.http.post<BillingDoc>(`${BASE}/docs`, body);
  }
  /** updated_at is the value read: the server refuses (409) when someone else saved since. */
  update(id: number, body: BillingInput & { updated_at: string }): Observable<BillingDoc> {
    return this.http.put<BillingDoc>(`${BASE}/docs/${id}`, body);
  }
  /** updated_at as for update. */
  setStatus(id: number, status: BillingStatus, updated_at: string): Observable<BillingDoc> {
    return this.http.post<BillingDoc>(`${BASE}/docs/${id}/status`, { status, updated_at });
  }
  slip(id: number): Observable<Blob> {
    return this.http.get(`${BASE}/docs/${id}/slip.pdf`, { responseType: 'blob' });
  }
  stock(): Observable<StockRow[]> {
    return this.http.get<StockRow[]>(`${BASE}/stock`);
  }
  items(q: string): Observable<BillingItem[]> {
    return this.http
      .get<BillingItem[] | null>(`${BASE}/items`, { params: new HttpParams().set('q', q) })
      .pipe(map((r) => r ?? []));
  }
}
