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
  create(body: BillingInput & { kind: BillingKind }): Observable<BillingDoc> {
    return this.http.post<BillingDoc>(`${BASE}/docs`, body);
  }
  /** updated_at is the value read: the server refuses (409) when someone else saved since. */
  update(id: number, body: BillingInput & { updated_at: string }): Observable<BillingDoc> {
    return this.http.put<BillingDoc>(`${BASE}/docs/${id}`, body);
  }
  setStatus(id: number, status: BillingStatus): Observable<BillingDoc> {
    return this.http.post<BillingDoc>(`${BASE}/docs/${id}/status`, { status });
  }
  slip(id: number): Observable<Blob> {
    return this.http.get(`${BASE}/docs/${id}/slip.pdf`, { responseType: 'blob' });
  }
  items(q: string): Observable<BillingItem[]> {
    return this.http
      .get<BillingItem[] | null>(`${BASE}/items`, { params: new HttpParams().set('q', q) })
      .pipe(map((r) => r ?? []));
  }
}
