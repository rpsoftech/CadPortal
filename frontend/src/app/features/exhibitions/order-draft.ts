import { Customer } from '../../core/exhibitions-api';

/** One line of a half-done order, as typed. */
export interface DraftLine {
  code: string;
  size: string;
  pieces: number;
  purity: string;
}

/** A new order that was not saved yet, kept in this browser so a sign-out or reload loses nothing. */
export interface OrderDraft {
  savedAt: number;
  customer: Customer | null;
  notes: string;
  sendWhatsApp: boolean;
  lines: DraftLine[];
}

/** A draft older than this is dropped rather than offered: the stall day it belonged to is over. */
export const DRAFT_MAX_AGE_MS = 24 * 3_600_000;

const PREFIX = 'cadportal.orderDraft.';

/** Each staff login keeps its own draft per exhibition, so a shared phone never shows another's order. */
export function draftKey(userId: number, exhibitionId: number): string {
  return `${PREFIX}${userId}.${exhibitionId}`;
}

/** Whether a draft holds anything worth keeping: a customer, a note or a design code. */
export function hasContent(d: Omit<OrderDraft, 'savedAt'>): boolean {
  return !!d.customer || !!d.notes.trim() || d.lines.some((l) => !!l.code.trim());
}

/** Keeps the draft, or forgets it when it holds nothing. Storage failures are ignored (it is a convenience). */
export function keepDraft(
  store: Storage,
  key: string,
  d: Omit<OrderDraft, 'savedAt'>,
  now: number,
): void {
  try {
    if (hasContent(d)) store.setItem(key, JSON.stringify({ ...d, savedAt: now }));
    else store.removeItem(key);
  } catch {
    /* storage full or blocked: nothing to do */
  }
}

/** The kept draft, or null when there is none, it is too old or it cannot be read (then it is removed). */
export function readDraft(store: Storage, key: string, now: number): OrderDraft | null {
  try {
    const raw = store.getItem(key);
    if (!raw) return null;
    const d = JSON.parse(raw) as OrderDraft;
    const ok =
      d &&
      typeof d.savedAt === 'number' &&
      now - d.savedAt < DRAFT_MAX_AGE_MS &&
      Array.isArray(d.lines) &&
      typeof d.notes === 'string';
    if (!ok || !hasContent(d)) {
      store.removeItem(key);
      return null;
    }
    return {
      savedAt: d.savedAt,
      customer: d.customer && typeof d.customer.id === 'number' ? d.customer : null,
      notes: d.notes,
      sendWhatsApp: d.sendWhatsApp !== false,
      lines: d.lines.map((l) => ({
        code: String(l?.code ?? ''),
        size: String(l?.size ?? ''),
        pieces: Number(l?.pieces) > 0 ? Number(l.pieces) : 1,
        purity: String(l?.purity ?? ''),
      })),
    };
  } catch {
    try {
      store.removeItem(key);
    } catch {
      /* ignore */
    }
    return null;
  }
}

/** Forgets the draft (the order was saved, or staff chose to start over). */
export function dropDraft(store: Storage, key: string): void {
  try {
    store.removeItem(key);
  } catch {
    /* ignore */
  }
}
