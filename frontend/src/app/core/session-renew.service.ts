import { HttpErrorResponse } from '@angular/common/http';
import { DestroyRef, Injectable, effect, inject, untracked } from '@angular/core';
import { catchError, of } from 'rxjs';
import { ApiService } from './api.service';
import { AuthService } from './auth.service';
import { ACTIVITY_KEY } from './idle.service';

/** Renew this long before the token runs out (or halfway, for a token with less than twice this left). */
export const RENEW_LEAD_MS = 10 * 60_000;
/** A failed renewal (not a 401) and a user not active at the moment are looked at again after this. */
export const RENEW_RETRY_MS = 60_000;

/** How long from now to renew a token that runs out at expiresAtMs. Never sooner than 5 seconds. */
export function renewDelayMs(expiresAtMs: number, nowMs: number): number {
  const left = expiresAtMs - nowMs;
  const lead = Math.min(RENEW_LEAD_MS, left / 2);
  return Math.max(5_000, left - lead);
}

/**
 * Whether the user counts as using the portal now, so their login is worth renewing: active within the idle
 * timeout. With no idle timeout (0) every signed-in tab is renewed, as no idle sign-out is wanted.
 */
export function activeEnough(
  lastActivityMs: number | null,
  nowMs: number,
  idleMinutes: number,
): boolean {
  if (!(idleMinutes > 0)) return true;
  return lastActivityMs !== null && nowMs - lastActivityMs < idleMinutes * 60_000;
}

function lastActivity(): number | null {
  try {
    const v = Number(localStorage.getItem(ACTIVITY_KEY));
    return Number.isFinite(v) && v > 0 ? v : null;
  } catch {
    return null;
  }
}

/**
 * Keeps a login in use from running out: shortly before the token's end, if the user has been active within
 * the idle timeout, it asks the server for a new token for the same login. A user who is not using the portal
 * is not renewed, so their login ends with the idle sign-out or the token, as before. The server stops moving
 * the end at SESSION_MAX_HOURS after sign-in; the user then signs in again.
 */
@Injectable({ providedIn: 'root' })
export class SessionRenewService {
  private readonly auth = inject(AuthService);
  private readonly api = inject(ApiService);
  private handle: ReturnType<typeof setTimeout> | null = null;
  private idleMinutes = 0;
  private busy = false;

  constructor() {
    effect(() => {
      const signedIn = this.auth.isAuthenticated();
      untracked(() => {
        if (!signedIn) return;
        this.api
          .authConfig()
          .pipe(catchError(() => of(null)))
          .subscribe((cfg) => (this.idleMinutes = Number(cfg?.idle_timeout_minutes ?? 0)));
      });
    });
    effect(() => {
      const exp = this.auth.expiresAt();
      untracked(() => (exp ? this.schedule(Date.parse(exp), renewDelayMs) : this.stop()));
    });
    // Timers run late after a phone sleeps, so look again when the page is shown.
    const onVisible = () => {
      const exp = this.auth.expiresAt();
      if (document.visibilityState === 'visible' && exp)
        this.schedule(Date.parse(exp), renewDelayMs);
    };
    document.addEventListener('visibilitychange', onVisible);
    inject(DestroyRef).onDestroy(() => {
      this.stop();
      document.removeEventListener('visibilitychange', onVisible);
    });
  }

  private schedule(expMs: number, delay: (exp: number, now: number) => number): void {
    this.stop();
    if (!(expMs > Date.now())) return;
    this.handle = setTimeout(() => this.due(expMs), delay(expMs, Date.now()));
  }

  private stop(): void {
    if (this.handle) clearTimeout(this.handle);
    this.handle = null;
  }

  private retryLater(expMs: number): void {
    this.schedule(expMs, (exp, now) =>
      Math.min(RENEW_RETRY_MS, Math.max(1_000, exp - now - 1_000)),
    );
  }

  private due(expMs: number): void {
    this.handle = null;
    if (this.busy || !this.auth.isAuthenticated()) return;
    if (!activeEnough(lastActivity(), Date.now(), this.idleMinutes)) {
      this.retryLater(expMs);
      return;
    }
    this.busy = true;
    this.auth.renew().subscribe({
      // A new end reschedules through the effect. At the maximum the end stays the same and nothing more runs.
      next: () => (this.busy = false),
      error: (e: unknown) => {
        this.busy = false;
        // A 401 has already signed the tab out (interceptor). Anything else: try again shortly.
        if (!(e instanceof HttpErrorResponse && e.status === 401)) this.retryLater(expMs);
      },
    });
  }
}
