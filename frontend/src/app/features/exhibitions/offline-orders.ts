import { Customer, ExOrderLineInput, StallDesignCode } from '../../core/exhibitions-api';

/**
 * Orders made on a stall phone without internet (Keyur, Dec 26: "design list on phone, order numbers
 * given on sync"). The phone keeps its own copy of the design list and alloys while it is online; an
 * order saved while offline waits on the phone with a reference of its own and gets its order number
 * when the phone is online again. The server takes the same reference only once, so a resend after a
 * lost answer never makes a second order.
 */

/** A new customer typed on the phone while offline; saved (or found by number) when the order is sent. */
export interface OfflineCustomer {
  name: string;
  country_code: string;
  mobile: string;
}

/** One order waiting on this phone. */
export interface PendingOrder {
  ref: string;
  exhibitionId: number;
  savedAt: number;
  /** A customer picked while online, or one typed offline. */
  customer: Customer | null;
  newCustomer: OfflineCustomer | null;
  notes: string;
  sendWhatsApp: boolean;
  lines: ExOrderLineInput[];
  /** Why the server refused it last time; staff fix it in the form. Empty while it only waits. */
  error: string;
}

export interface DesignCopy {
  at: number;
  designs: StallDesignCode[];
}

const PENDING = 'cadportal.pendingOrders.';
const DESIGNS = 'cadportal.stallDesigns';
const ALLOYS = 'cadportal.stallAlloys';

/** Each staff login keeps its own waiting orders, so a shared phone never sends another's order. */
export function pendingKey(userId: number): string {
  return PENDING + userId;
}

/** A reference no other phone will pick: time plus random letters. */
export function newRef(now = Date.now(), rand: () => number = Math.random): string {
  let r = '';
  for (let i = 0; i < 10; i++) r += 'abcdefghijkmnpqrstuvwxyz23456789'[Math.floor(rand() * 32)];
  return `ph-${now.toString(36)}-${r}`;
}

function read<T>(store: Storage, key: string, fallback: T): T {
  try {
    const raw = store.getItem(key);
    return raw ? (JSON.parse(raw) as T) : fallback;
  } catch {
    return fallback;
  }
}

/** Writes and says whether it worked: a full phone must not lose an order quietly. */
function write(store: Storage, key: string, value: unknown): boolean {
  try {
    store.setItem(key, JSON.stringify(value));
    return true;
  } catch {
    return false;
  }
}

export function readPending(store: Storage, key: string): PendingOrder[] {
  const list = read<PendingOrder[]>(store, key, []);
  return Array.isArray(list)
    ? list.filter((o) => o && typeof o.ref === 'string' && Array.isArray(o.lines))
    : [];
}

export function writePending(store: Storage, key: string, list: PendingOrder[]): boolean {
  if (!list.length) {
    try {
      store.removeItem(key);
    } catch {
      /* ignore */
    }
    return true;
  }
  return write(store, key, list);
}

export function keepDesigns(store: Storage, designs: StallDesignCode[], now = Date.now()): boolean {
  return write(store, DESIGNS, { at: now, designs } satisfies DesignCopy);
}

export function readDesigns(store: Storage): DesignCopy | null {
  const d = read<DesignCopy | null>(store, DESIGNS, null);
  return d && Array.isArray(d.designs) ? d : null;
}

export function keepAlloys(store: Storage, codes: string[]): void {
  if (codes.length) write(store, ALLOYS, codes);
}

export function readAlloys(store: Storage): string[] {
  const a = read<string[]>(store, ALLOYS, []);
  return Array.isArray(a) ? a.filter((x) => typeof x === 'string') : [];
}

/** Designs from the phone's copy for what was typed: the exact code first, then codes, then names. */
export function searchDesigns(designs: StallDesignCode[], q: string, limit = 8): StallDesignCode[] {
  const t = q.trim().toLowerCase();
  if (t.length < 2) return [];
  const exact = designs.filter((d) => d.code.toLowerCase() === t);
  const code = designs.filter(
    (d) => d.code.toLowerCase() !== t && d.code.toLowerCase().includes(t),
  );
  const name = designs.filter(
    (d) => !d.code.toLowerCase().includes(t) && d.name.toLowerCase().includes(t),
  );
  return [...exact, ...code, ...name].slice(0, limit);
}

/** The codes of an order that the phone's copy does not know, so staff can fix them before saving. */
export function unknownCodes(designs: StallDesignCode[], lines: ExOrderLineInput[]): string[] {
  const known = new Set(designs.map((d) => d.code.toLowerCase()));
  return lines.map((l) => l.design_code.trim()).filter((c) => c && !known.has(c.toLowerCase()));
}

/** True for an answer that never came (no internet, server away), as opposed to a refusal. */
export function isOffline(e: unknown): boolean {
  const status = (e as { status?: number } | null)?.status;
  return status === 0 || status === 502 || status === 503 || status === 504;
}
