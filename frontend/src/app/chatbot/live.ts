import { HttpErrorResponse } from '@angular/common/http';
import { DestroyRef, inject } from '@angular/core';
import type { ChatLine, Conversation } from './chatbot-api';

/** How often an open chat bot screen looks for news. */
export const LIVE_EVERY_MS = 5000;

/** Runs fn every few seconds while the page is in front. Call it where inject() works. */
export function whileInFront(fn: () => void): void {
  const timer = setInterval(() => {
    if (document.visibilityState !== 'hidden') fn();
  }, LIVE_EVERY_MS);
  inject(DestroyRef).onDestroy(() => clearInterval(timer));
}

/** Whether a load failed in a way that asking again will not mend: signed out, not allowed, or gone. */
export function gone(e: Error | undefined): boolean {
  const why = e?.cause ?? e; // a resource wraps what was thrown
  return why instanceof HttpErrorResponse && [401, 403, 404].includes(why.status);
}

export const STATUS_LABELS: Record<Conversation['status'], string> = {
  active: 'Chatting',
  paused: 'Waiting for a person',
  done: 'Finished',
  stopped: 'Asked for no messages',
};

/** How far a line got, in words; nothing for a line that is not the bot's. */
export function deliveryLabel(l: ChatLine): string {
  if (l.from !== 'bot') return '';
  return {
    '': 'Waiting to be sent',
    failed: 'Not sent',
    sent: 'Sent',
    delivered: 'Delivered',
    read: 'Read',
  }[l.delivery];
}
