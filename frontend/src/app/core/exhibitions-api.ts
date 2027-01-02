import { HttpClient, HttpEvent, HttpParams, HttpResponse } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, map } from 'rxjs';

const BASE = '/api/v1';

/** An exhibition (GGJS and later ones), each with its own visitor form. */
export interface WhatsAppLogRow {
  id: number;
  kind: string;
  to_number: string;
  body: string;
  status: 'sent' | 'failed';
  error: string;
  created_at: string;
  customer_id: number | null;
  customer_name: string;
  sent_by_name: string;
}

export interface BulkResult {
  recipients: number;
  preview: string;
  batch?: string;
  queued: boolean;
}

export interface BulkBatch {
  batch: string;
  created_at: string;
  sample: string;
  total: number;
  queued: number;
  sent: number;
  failed: number;
  skipped: number;
}

export interface WhatsAppTestResult {
  to: string;
  sent: boolean;
  error?: string;
  server: string;
}

export interface Exhibition {
  id: number;
  name: string;
  place: string;
  starts_on: string;
  ends_on: string;
  announcement_link: string;
  visitor_token: string;
  /** /visit/<token>: the page the stall QR code opens. */
  visitor_path: string;
  /** The same with the portal's public address, when the server knows it. */
  visitor_url: string;
  form_open: boolean;
  visitors: number;
  orders: number;
}

export interface ExhibitionInput {
  name: string;
  place: string;
  starts_on: string;
  ends_on: string;
  announcement_link: string;
  form_open?: boolean;
}

export type CustomerType = '' | 'retail' | 'wholesale';

export interface Customer {
  id: number;
  name: string;
  /** Country code, digits without the +, e.g. 91. */
  country_code: string;
  /** The number without its country code, e.g. 9876543210. */
  mobile: string;
  city: string;
  shop_name: string;
  customer_type: CustomerType;
  gst_number: string;
  whatsapp_consent: boolean;
  source: 'staff' | 'visitor_form' | 'import' | 'whatsapp';
  /** When the number was last proven with a WhatsApp code; null when never. */
  whatsapp_verified_at: string | null;
  whatsapp_opt_out: boolean;
  whatsapp_status: 'unknown' | 'on_whatsapp' | 'not_on_whatsapp';
  staff_checked_at: string | null;
  created_at: string;
  /** Only when adding: the mobile number was already in the list (the record was not changed). */
  existing?: boolean;
  /** Only from the phone lookup: the number is one of this shop's other numbers, not its own. */
  matched_contact?: { name: string; role: string };
  /** Set when a visiting card photo is saved (empty when none). */
  card_photo_key?: string;
  /** Only from the phone lookup: the shop's other numbers. */
  contacts?: ContactNumber[];
  /** Only from the phone lookup with an exhibition: already marked as its visitor. */
  visited?: boolean;
  /** Only from the phone lookup: the newest remarks, newest first. */
  last_remarks?: { body: string; by: string; exhibition_name: string; at: string }[];
  /** Only from the phone lookup: designs they liked. */
  liked_designs?: { code: string; name: string }[];
  /** Only from the phone lookup: their newest orders and what was asked for (no prices). */
  recent_orders?: OrderSummary[];
}

/** A customer's order as the reception summary shows it. */
export interface OrderSummary {
  id: number;
  number: string;
  status: 'asked' | 'dropped';
  created_at: string;
  exhibition_name: string;
  pieces: number;
  /** "Lakshmiji-1-1 × 2 999, Ganesh-1-1 × 1 22K" */
  items: string;
}

/** A labelled picture reception shows visitors (a QR code for the group, the contact card, a chat). */
export interface StallAsset {
  id: number;
  exhibition_id?: number;
  title: string;
  /** Shown at every exhibition. */
  default: boolean;
  /** Shows the picture for a while. */
  view_url: string;
}

/** Reception's today counter for an exhibition (day "" counts every day). */
export interface DayStats {
  day: string;
  visitors: number;
  new_visitors: number;
  returning: number;
  interested: number;
  no_card: number;
  orders: number;
  pieces: number;
}

/** One of a shop's other numbers, as the reception summary shows it. */
export interface ContactNumber {
  name: string;
  role: string;
  country_code: string;
  mobile: string;
}

/** The answer to marking a visit: already is true when the customer was marked before. */
export interface VisitMarked {
  customer: Customer;
  already: boolean;
}

export interface CustomerInput {
  name: string;
  /** Digits without the +; empty means India (91). */
  country_code?: string;
  mobile: string;
  city: string;
  shop_name: string;
  customer_type: CustomerType;
  gst_number?: string;
  whatsapp_consent: boolean;
  /** Proof from a checked WhatsApp code for this number; staff may save without one. */
  otp_proof?: string;
}

export interface Visitor {
  visit_id: number;
  interest: '' | 'interested' | 'not_interested';
  visit_source: 'staff' | 'visitor_form' | 'whatsapp';
  first_seen_at: string;
  last_seen_at: string;
  id: number;
  name: string;
  country_code: string;
  mobile: string;
  city: string;
  shop_name: string;
  customer_type: CustomerType;
  whatsapp_consent: boolean;
  /** A visiting card photo is saved. */
  has_card_photo: boolean;
  /** Name, shop or city is still empty (a WhatsApp chat stopped halfway): staff fill it from the card. */
  details_missing: boolean;
  orders: number;
}

export interface ExOrderLineInput {
  design_code: string;
  pieces: number;
  purity: string;
  /** Empty takes the design's default size. */
  size?: string;
  /** A photo of the piece taken at the stall; with no design code the line waits for its code. */
  photo_key?: string;
  notes?: string;
}

export interface ExOrderLine extends ExOrderLineInput {
  size: string;
  position: number;
  design_id: number | null;
  design_name: string;
  photo_url?: string;
  notes: string;
  /** A photo item with no design code yet: it must be matched before the order goes to the factory. */
  needs_design: boolean;
}

/** A design as the visitor sees it on their link: no prices or weights. */
export interface PickDesign {
  code: string;
  name: string;
  size: string;
  category: string;
  locked_alloy?: string;
  photo_url?: string;
}

/** The visitor's design link page. */
export interface PublicPick {
  exhibition: string;
  name: string;
  expires_at: string;
  alloys: string[];
  designs: PickDesign[];
  requests: number;
  max_requests: number;
}

/** A photo of a piece taken for an order line. */
export interface OrderPhoto {
  key: string;
  view_url: string;
}

/** A visitor's own link to pick designs (as staff see it). path is only there when it was just made. */
export interface DesignLink {
  id: number;
  exhibition_id: number;
  exhibition_name?: string;
  category_ids: number[];
  expires_at: string;
  revoked_at?: string;
  opened_at?: string;
  opens: number;
  requests: number;
  active: boolean;
  created_at: string;
  path?: string;
  url?: string;
  /** The queued WhatsApp message that carries the link, when it was sent. */
  queue_id?: number;
}

/** Where one queued WhatsApp message stands; error is the WhatsApp server's reason when it failed. */
export interface QueuedStatus {
  id: number;
  kind: string;
  status: 'queued' | 'sent' | 'failed' | 'skipped';
  error?: string;
  sent_at?: string;
}

export interface WhatsAppMessage {
  id: number;
  kind: 'order' | 'greeting';
  to_number: string;
  status: 'sent' | 'failed';
  error: string;
  created_at: string;
  sent_by_name: string;
}

/** requested: sent by the visitor from their design link, waiting for staff to confirm. */
export type ExOrderStatus = 'asked' | 'dropped' | 'requested';

export interface ExOrder {
  id: number;
  number: string;
  status: ExOrderStatus;
  /** Photo lines still without a design code. */
  needs_design: number;
  from_link: boolean;
  notes: string;
  exhibition_id: number;
  exhibition_name: string;
  customer: Customer;
  lines: ExOrderLine[];
  pieces: number;
  whatsapp_sent_at: string | null;
  created_at: string;
  created_by_name: string;
  /** On a newly made order: "sending" when its slip is on its way on WhatsApp, else why not. */
  auto_send?: string;
  messages: WhatsAppMessage[];
}

export interface ExOrderRow {
  id: number;
  number: string;
  status: ExOrderStatus;
  needs_design: number;
  notes: string;
  customer_id: number;
  customer_name: string;
  customer_country_code: string;
  customer_mobile: string;
  customer_city: string;
  customer_consent: boolean;
  whatsapp_sent_at: string | null;
  created_at: string;
  created_by_name: string;
  pieces: number;
  line_count: number;
}

export interface CustomerDetail extends Customer {
  visits: {
    id: number;
    exhibition_id: number;
    exhibition_name: string;
    interest: string;
    first_seen_at: string;
  }[];
  remarks: {
    id: number;
    body: string;
    created_at: string;
    created_by_name: string;
    exhibition_name: string;
  }[];
  orders: {
    id: number;
    number: string;
    status: string;
    exhibition_name: string;
    created_at: string;
  }[];
  messages: WhatsAppMessage[];
  /** Welcome, contact card and design list messages, sent or waiting their turn. */
  queue: QueuedMessage[];
  contacts: ShopContact[];
  /** Shows the visiting card photo for a while; empty when there is none. */
  card_photo_url: string;
}

export type WhatsAppStatus = 'unknown' | 'on_whatsapp' | 'not_on_whatsapp';

export interface ShopContact {
  id: number;
  name: string;
  role: '' | 'owner' | 'partner' | 'manager' | 'staff' | 'other';
  country_code: string;
  mobile: string;
  whatsapp_status: WhatsAppStatus;
  staff_checked_at: string | null;
  staff_checked_by_name: string;
  opted_out: boolean;
}

export interface QueuedMessage {
  id: number;
  kind: 'greeting' | 'contact_card' | 'liked_designs' | 'design_link';
  to_numbers: string[];
  status: 'queued' | 'sent' | 'failed' | 'skipped';
  error: string;
  created_at: string;
  sent_at: string | null;
}

export interface LikedDesign {
  design_id: number;
  code: string;
  name: string;
  size: string;
}

export interface Placeholder {
  tag: string;
  meaning: string;
  example: string;
}

export interface ExhibitionMessages {
  otp_template: string;
  welcome_template: string;
  contact_name: string;
  contact_numbers: string;
  effective: { otp_template: string; welcome_template: string };
  effective_contact_name: string;
  effective_contact_numbers: string;
  contact_card: boolean;
  contact_card_file: string;
  preview_otp: string;
  preview_welcome: string;
  placeholders: Placeholder[];
}

/** An exhibition's WhatsApp chat: the code its chat QR carries, the message it pre-types, its bot flow. */
export interface ExhibitionChat {
  code: string;
  hello: string;
  flow_id: number;
  on: boolean;
  bot_on: boolean;
}

export interface TopDesign {
  design_code: string;
  design_name: string;
  orders: number;
  pieces: number;
}

export interface CustomerImportResult {
  headings: string[];
  guess: Record<string, string>;
  rows: number;
  new: number;
  updated: number;
  problems: { line: number; message: string }[];
  preview: {
    line: number;
    name: string;
    country_code: string;
    mobile: string;
    city: string;
    shop_name: string;
    existing: boolean;
  }[];
  committed: boolean;
}

/** A design as stall staff see it: no CAD files, costing or net weight. */
/** A design as a stall phone keeps it for orders made without internet. */
export interface StallDesignCode {
  code: string;
  name: string;
  size: string;
  locked_alloy: string;
}

export interface StallDesign {
  id: number;
  code: string;
  name: string;
  size: string;
  /** The one alloy the design is made in; empty lets any alloy be picked. */
  locked_alloy?: string;
  /** Gross weight per metal of the first variation, heaviest alloy first; empty gross_g when unknown. */
  weights: { metal: string; gross_g: string }[];
}

export type TagFormat = 'item' | 'weights';

export interface TagsRequest {
  design_ids: number[];
  codes: string[];
  category_id: number;
  copies: number;
  format: TagFormat;
  metal_codes: string[];
  /** folded (default): a QR code on each half of a folding tag; single: one strip. */
  layout?: 'folded' | 'single';
  width_mm?: number;
  height_mm?: number;
  /** Where a folding tag folds, from its start (the first half's length), in mm. */
  fold_mm?: number;
  /** The second half's printable length, in mm. */
  half2_mm?: number;
  /** Moves everything on the tag right (negative: left), in mm. */
  shift_mm?: number;
}

export interface PublicExhibition {
  name: string;
  place: string;
  starts_on: string;
  ends_on: string;
  open: boolean;
  /** The visitor checks their number with a WhatsApp code before the form is sent. */
  otp_required: boolean;
}

export interface OtpSent {
  country_code: string;
  mobile: string;
  expires_in_seconds: number;
}

export interface OtpChecked {
  otp_proof: string;
  /** The details saved for this number, shown once the visitor proved it is theirs. */
  known: { name: string; city: string; shop_name: string; customer_type: CustomerType } | null;
}

export interface CustomerPage {
  items: Customer[];
  total: number;
}

/** Formats 919876543210 as +91 98765 43210 (other countries: + and the digits). */
export function formatMobile(m: string, cc = '91'): string {
  if (!m) return '';
  if (cc === '91' && /^[6-9]\d{9}$/.test(m)) return `+91 ${m.slice(0, 5)} ${m.slice(5)}`;
  return `+${cc} ${m}`;
}

/** The wa.me chat link for a number, for staff who want to open the chat themselves. */
export function chatLink(m: string, cc = '91'): string {
  return `https://wa.me/${cc}${m}`;
}

@Injectable({ providedIn: 'root' })
export class ExhibitionsApi {
  private readonly http = inject(HttpClient);

  list(): Observable<Exhibition[]> {
    return this.http.get<Exhibition[]>(`${BASE}/exhibitions`);
  }
  get(id: number): Observable<Exhibition> {
    return this.http.get<Exhibition>(`${BASE}/exhibitions/${id}`);
  }
  create(body: ExhibitionInput): Observable<Exhibition> {
    return this.http.post<Exhibition>(`${BASE}/exhibitions`, body);
  }
  update(id: number, body: ExhibitionInput): Observable<Exhibition> {
    return this.http.put<Exhibition>(`${BASE}/exhibitions/${id}`, body);
  }
  newVisitorToken(id: number): Observable<Exhibition> {
    return this.http.post<Exhibition>(`${BASE}/exhibitions/${id}/visitor-token`, {});
  }
  visitorPoster(id: number): Observable<Blob> {
    return this.http.get(`${BASE}/exhibitions/${id}/visitor-poster.pdf`, { responseType: 'blob' });
  }
  /** The pictures reception can show at this exhibition: its own, then the defaults. */
  /** A photo of a piece for an order line, for a design not on the portal yet. */
  addOrderPhoto(exhibitionId: number, file: Blob): Observable<OrderPhoto> {
    return this.http.post<OrderPhoto>(`${BASE}/exhibitions/${exhibitionId}/order-photos`, file, {
      headers: { 'Content-Type': file.type || 'application/octet-stream' },
    });
  }
  designLinks(customerId: number): Observable<DesignLink[]> {
    return this.http.get<DesignLink[]>(`${BASE}/customers/${customerId}/design-links`);
  }
  makeDesignLink(
    customerId: number,
    body: { exhibition_id: number; category_ids: number[]; days: number; send?: boolean },
  ): Observable<DesignLink> {
    return this.http.post<DesignLink>(`${BASE}/customers/${customerId}/design-links`, body);
  }
  queuedStatus(customerId: number, id: number): Observable<QueuedStatus> {
    return this.http.get<QueuedStatus>(`${BASE}/customers/${customerId}/queue/${id}`);
  }
  /** Sends a failed message again; only on a staff press, never on its own. */
  retryQueued(customerId: number, id: number): Observable<QueuedStatus> {
    return this.http.post<QueuedStatus>(`${BASE}/customers/${customerId}/queue/${id}/retry`, {});
  }
  revokeDesignLink(id: number): Observable<DesignLink> {
    return this.http.post<DesignLink>(`${BASE}/design-links/${id}/revoke`, {});
  }
  stallAssets(id: number): Observable<StallAsset[]> {
    return this.http.get<StallAsset[]>(`${BASE}/exhibitions/${id}/stall-assets`);
  }
  /** Admin: add a labelled picture for this exhibition, or for every exhibition when id is 0. */
  addStallAsset(id: number, title: string, file: Blob): Observable<HttpEvent<StallAsset>> {
    const url = id > 0 ? `${BASE}/exhibitions/${id}/stall-assets` : `${BASE}/stall-assets`;
    return this.http.post<StallAsset>(url, file, {
      params: new HttpParams().set('title', title),
      headers: { 'Content-Type': file.type || 'application/octet-stream' },
      reportProgress: true,
      observe: 'events',
    });
  }
  deleteStallAsset(id: number): Observable<unknown> {
    return this.http.delete(`${BASE}/stall-assets/${id}`);
  }
  dayStats(id: number, day = ''): Observable<DayStats> {
    const params = new HttpParams().set('day', day);
    return this.http.get<DayStats>(`${BASE}/exhibitions/${id}/day-stats`, { params });
  }
  /** The exhibition on today (a 404 when none is on). */
  current(): Observable<Exhibition> {
    return this.http.get<Exhibition>(`${BASE}/exhibitions/current`);
  }
  /** Mark a saved customer as a visitor of this exhibition; their details are not changed. */
  markVisit(id: number, customerId: number): Observable<VisitMarked> {
    return this.http.post<VisitMarked>(`${BASE}/exhibitions/${id}/visitors/${customerId}`, {});
  }
  visitors(id: number): Observable<Visitor[]> {
    return this.http.get<Visitor[]>(`${BASE}/exhibitions/${id}/visitors`);
  }
  setInterest(id: number, customerId: number, interest: Visitor['interest']): Observable<unknown> {
    return this.http.put(`${BASE}/exhibitions/${id}/visitors/${customerId}/interest`, { interest });
  }
  orders(id: number, day = '', customerId = 0): Observable<ExOrderRow[]> {
    let params = new HttpParams();
    if (day) params = params.set('day', day);
    if (customerId) params = params.set('customer_id', customerId);
    return this.http.get<ExOrderRow[]>(`${BASE}/exhibitions/${id}/orders`, { params });
  }
  dayPdf(id: number, day: string): Observable<Blob> {
    const params = day ? new HttpParams().set('day', day) : undefined;
    return this.http.get(`${BASE}/exhibitions/${id}/orders.pdf`, { params, responseType: 'blob' });
  }
  createOrder(
    exhibitionId: number,
    body: {
      customer_id: number;
      notes: string;
      lines: ExOrderLineInput[];
      /** Send the slip on WhatsApp when saved (on unless staff turn it off). */
      send_whatsapp?: boolean;
      /** The phone's own reference for an order saved without internet; sent twice, one order. */
      client_ref?: string;
    },
  ): Observable<ExOrder> {
    return this.http.post<ExOrder>(`${BASE}/exhibitions/${exhibitionId}/orders`, body);
  }
  order(id: number): Observable<ExOrder> {
    return this.http.get<ExOrder>(`${BASE}/exhibition-orders/${id}`);
  }
  updateOrder(
    id: number,
    body: { notes: string; status?: string; lines?: ExOrderLineInput[] },
  ): Observable<ExOrder> {
    return this.http.put<ExOrder>(`${BASE}/exhibition-orders/${id}`, body);
  }
  slip(id: number): Observable<Blob> {
    return this.http.get(`${BASE}/exhibition-orders/${id}/slip.pdf`, { responseType: 'blob' });
  }
  sendWhatsApp(id: number, again = false): Observable<ExOrder> {
    return this.http.post<ExOrder>(`${BASE}/exhibition-orders/${id}/whatsapp`, { again });
  }
  whatsappStatus(): Observable<{
    enabled: boolean;
    staff_otp_required?: boolean;
    /** This login may correct a saved customer's mobile number (named on the server). */
    can_change_mobile?: boolean;
  }> {
    return this.http.get<{
      enabled: boolean;
      staff_otp_required?: boolean;
      can_change_mobile?: boolean;
    }>(`${BASE}/whatsapp/status`);
  }
  /** Queues an exhibition's welcome for a customer; again repeats one that already went. */
  sendWelcome(
    customerId: number,
    exhibitionId: number,
    again = false,
  ): Observable<{ queued: boolean }> {
    return this.http.post<{ queued: boolean }>(`${BASE}/customers/${customerId}/welcome`, {
      exhibition_id: exhibitionId,
      again,
    });
  }
  sendBulk(body: {
    exhibition_id: number;
    message: string;
    dry_run: boolean;
  }): Observable<BulkResult> {
    return this.http.post<BulkResult>(`${BASE}/whatsapp/bulk`, body);
  }
  bulkBatches(): Observable<BulkBatch[]> {
    return this.http.get<BulkBatch[]>(`${BASE}/whatsapp/bulk`);
  }
  cancelBulk(batch: string): Observable<{ cancelled: number }> {
    return this.http.post<{ cancelled: number }>(
      `${BASE}/whatsapp/bulk/${encodeURIComponent(batch)}/cancel`,
      {},
    );
  }
  /** Recent WhatsApp sends for the admin, newest first. */
  whatsappLog(failedOnly: boolean): Observable<WhatsAppLogRow[]> {
    let params = new HttpParams();
    if (failedOnly) params = params.set('failed', '1');
    return this.http.get<WhatsAppLogRow[]>(`${BASE}/whatsapp/log`, { params });
  }
  /** Sends one test message with the saved WhatsApp settings. */
  whatsappTest(countryCode: string, mobile: string, card = false): Observable<WhatsAppTestResult> {
    return this.http.post<WhatsAppTestResult>(
      `${BASE}/settings/whatsapp-test${card ? '?card=1' : ''}`,
      {
        country_code: countryCode,
        mobile,
      },
    );
  }
  customers(
    q: string,
    limit = 50,
    offset = 0,
    exhibitionId = 0,
    checked: '' | 'yes' | 'no' = '',
  ): Observable<CustomerPage> {
    let params = new HttpParams().set('limit', limit).set('offset', offset);
    if (q) params = params.set('q', q);
    if (checked) params = params.set('checked', checked);
    if (exhibitionId) params = params.set('exhibition_id', exhibitionId);
    return this.http.get<Customer[]>(`${BASE}/customers`, { params, observe: 'response' }).pipe(
      map((r: HttpResponse<Customer[]>) => ({
        items: r.body ?? [],
        total: Number(r.headers.get('X-Total-Count') ?? 0),
      })),
    );
  }
  addCustomer(body: CustomerInput & { exhibition_id?: number }): Observable<Customer> {
    return this.http.post<Customer>(`${BASE}/customers`, body);
  }
  addContacts(
    id: number,
    contacts: { name: string; role: string; country_code: string; mobile: string }[],
    move = false,
  ): Observable<ShopContact[]> {
    return this.http.post<ShopContact[]>(`${BASE}/customers/${id}/contacts`, { contacts, move });
  }
  updateContact(
    id: number,
    cid: number,
    body: { name: string; role: string; staff_checked: boolean; opted_out: boolean },
  ): Observable<ShopContact[]> {
    return this.http.put<ShopContact[]>(`${BASE}/customers/${id}/contacts/${cid}`, body);
  }
  deleteContact(id: number, cid: number): Observable<unknown> {
    return this.http.delete(`${BASE}/customers/${id}/contacts/${cid}`);
  }
  setOptOut(id: number, opt_out: boolean): Observable<Customer> {
    return this.http.put<Customer>(`${BASE}/customers/${id}/opt-out`, { opt_out });
  }
  setStaffCheck(id: number, staff_checked: boolean): Observable<Customer> {
    return this.http.put<Customer>(`${BASE}/customers/${id}/staff-check`, { staff_checked });
  }
  /** Sends a visiting card photo, reporting upload progress (HttpEventType.UploadProgress events). */
  uploadCardPhoto(id: number, file: Blob): Observable<HttpEvent<Customer>> {
    return this.http.put<Customer>(`${BASE}/customers/${id}/card-photo`, file, {
      headers: { 'Content-Type': file.type || 'application/octet-stream' },
      reportProgress: true,
      observe: 'events',
    });
  }
  likedDesigns(id: number): Observable<LikedDesign[]> {
    return this.http.get<LikedDesign[]>(`${BASE}/customers/${id}/liked`);
  }
  likeDesign(id: number, design_code: string, exhibition_id = 0): Observable<LikedDesign[]> {
    return this.http.post<LikedDesign[]>(`${BASE}/customers/${id}/liked`, {
      design_code,
      exhibition_id,
    });
  }
  unlikeDesign(id: number, designId: number): Observable<LikedDesign[]> {
    return this.http.delete<LikedDesign[]>(`${BASE}/customers/${id}/liked/${designId}`);
  }
  sendLikedDesigns(id: number): Observable<unknown> {
    return this.http.post(`${BASE}/customers/${id}/liked/send`, {});
  }
  exhibitionMessages(id: number): Observable<ExhibitionMessages> {
    return this.http.get<ExhibitionMessages>(`${BASE}/exhibitions/${id}/messages`);
  }
  exhibitionChat(id: number): Observable<ExhibitionChat> {
    return this.http.get<ExhibitionChat>(`/api/v1/exhibitions/${id}/chat`);
  }

  makeExhibitionChat(id: number): Observable<ExhibitionChat> {
    return this.http.post<ExhibitionChat>(`/api/v1/exhibitions/${id}/chat`, {});
  }

  updateExhibitionMessages(
    id: number,
    body: Pick<
      ExhibitionMessages,
      'otp_template' | 'welcome_template' | 'contact_name' | 'contact_numbers' | 'contact_card'
    >,
  ): Observable<ExhibitionMessages> {
    return this.http.put<ExhibitionMessages>(`${BASE}/exhibitions/${id}/messages`, body);
  }
  /** Uploads an exhibition's own contact card (.vcf), sent as it is after the welcome. */
  setContactCardFile(id: number, file: File): Observable<ExhibitionMessages> {
    const form = new FormData();
    form.append('file', file);
    return this.http.put<ExhibitionMessages>(`${BASE}/exhibitions/${id}/contact-card`, form);
  }
  clearContactCardFile(id: number): Observable<ExhibitionMessages> {
    return this.http.delete<ExhibitionMessages>(`${BASE}/exhibitions/${id}/contact-card`);
  }
  topDesigns(id: number, day = ''): Observable<TopDesign[]> {
    const params = day ? new HttpParams().set('day', day) : undefined;
    return this.http.get<TopDesign[]>(`${BASE}/exhibitions/${id}/top-designs`, { params });
  }
  sendTopDesigns(
    id: number,
    day: string,
    preview: boolean,
  ): Observable<{ recipients: number; message: string; queued: boolean }> {
    return this.http.post<{ recipients: number; message: string; queued: boolean }>(
      `${BASE}/exhibitions/${id}/top-designs/send`,
      { day, preview },
    );
  }
  backupSlipsPdf(id: number, pages = 5): Observable<Blob> {
    return this.http.get(`${BASE}/exhibitions/${id}/backup-slips.pdf`, {
      params: new HttpParams().set('pages', pages),
      responseType: 'blob',
    });
  }
  importCustomers(
    csv: string,
    mapping: Record<string, string>,
    commit: boolean,
  ): Observable<CustomerImportResult> {
    return this.http.post<CustomerImportResult>(`${BASE}/customers/import`, {
      csv,
      mapping,
      commit,
    });
  }
  customer(id: number): Observable<CustomerDetail> {
    return this.http.get<CustomerDetail>(`${BASE}/customers/${id}`);
  }
  updateCustomer(id: number, body: CustomerInput): Observable<Customer> {
    return this.http.put<Customer>(`${BASE}/customers/${id}`, body);
  }
  /** Admin only: correct a saved customer's mobile number (it then counts as not checked). */
  changeCustomerMobile(id: number, country_code: string, mobile: string): Observable<Customer> {
    return this.http.put<Customer>(`${BASE}/customers/${id}/mobile`, { country_code, mobile });
  }
  addRemark(id: number, body: string, exhibitionId = 0): Observable<unknown> {
    return this.http.post(`${BASE}/customers/${id}/remarks`, { body, exhibition_id: exhibitionId });
  }
  /** Design codes that start with or contain the typed text, for the order line suggestions. */
  /** Every design's code, name, size and alloy lock, for the phone's own copy (orders without internet). */
  stallDesignCodes(): Observable<StallDesignCode[]> {
    return this.http.get<StallDesignCode[]>(`${BASE}/stall/design-codes`);
  }
  suggestDesigns(q: string): Observable<StallDesign[]> {
    const params = new HttpParams().set('q', q).set('limit', 8);
    return this.http.get<StallDesign[]>(`${BASE}/stall/designs`, { params });
  }

  /** Item tags for the thermal label printer (81 x 12 mm by default), one per page. */
  tagsPdf(body: TagsRequest): Observable<Blob> {
    return this.http.post(`${BASE}/exports/item-tags-pdf`, body, { responseType: 'blob' });
  }

  // The public visitor form (no sign-in).
  visitorSendOtp(token: string, country_code: string, mobile: string): Observable<OtpSent> {
    return this.http.post<OtpSent>(`${BASE}/public/visit/${encodeURIComponent(token)}/otp`, {
      country_code,
      mobile,
    });
  }
  visitorCheckOtp(
    token: string,
    country_code: string,
    mobile: string,
    code: string,
  ): Observable<OtpChecked> {
    return this.http.post<OtpChecked>(
      `${BASE}/public/visit/${encodeURIComponent(token)}/otp/check`,
      {
        country_code,
        mobile,
        code,
      },
    );
  }
  staffSendOtp(country_code: string, mobile: string): Observable<OtpSent> {
    return this.http.post<OtpSent>(`${BASE}/customers/otp`, { country_code, mobile });
  }
  staffCheckOtp(country_code: string, mobile: string, code: string): Observable<OtpChecked> {
    return this.http.post<OtpChecked>(`${BASE}/customers/otp/check`, {
      country_code,
      mobile,
      code,
    });
  }
  /** Cities already saved on customers, most used first, for the city field's suggestions. */
  customerCities(): Observable<string[]> {
    return this.http.get<string[]>(`${BASE}/customers/cities`);
  }
  /** The customer saved for this number, or a 404. With an exhibition, visited says whether they are marked. */
  lookupCustomer(country_code: string, mobile: string, exhibitionId = 0): Observable<Customer> {
    let params = new HttpParams().set('country_code', country_code).set('mobile', mobile);
    if (exhibitionId > 0) params = params.set('exhibition_id', exhibitionId);
    return this.http.get<Customer>(`${BASE}/customers/lookup`, { params });
  }
  /** A visitor's own design link (no login). */
  publicPick(token: string): Observable<PublicPick> {
    return this.http.get<PublicPick>(`${BASE}/public/pick/${encodeURIComponent(token)}`);
  }
  sendPickOrder(
    token: string,
    body: { notes: string; lines: { design_code: string; pieces: number; purity: string }[] },
  ): Observable<{ number: string; pieces: number }> {
    return this.http.post<{ number: string; pieces: number }>(
      `${BASE}/public/pick/${encodeURIComponent(token)}/order`,
      body,
    );
  }
  publicVisit(token: string): Observable<PublicExhibition> {
    return this.http.get<PublicExhibition>(`${BASE}/public/visit/${encodeURIComponent(token)}`);
  }
  submitVisit(
    token: string,
    body: CustomerInput & { website: string },
  ): Observable<{ announcement_link: string }> {
    return this.http.post<{ announcement_link: string }>(
      `${BASE}/public/visit/${encodeURIComponent(token)}`,
      body,
    );
  }
}

/** Today's date at the exhibition (India), as the server counts a day: 2026-12-26. */
export function exhibitionToday(now = new Date()): string {
  const ist = new Date(now.getTime() + (5 * 60 + 30) * 60_000);
  return ist.toISOString().slice(0, 10);
}
