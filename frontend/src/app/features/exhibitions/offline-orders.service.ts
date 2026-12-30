import { Injectable, OnDestroy, computed, effect, inject, signal } from '@angular/core';
import { MatSnackBar } from '@angular/material/snack-bar';
import { Observable, firstValueFrom, of, switchMap } from 'rxjs';
import { AuthService } from '../../core/auth.service';
import { toApiError } from '../../core/errors';
import { ExOrder, ExhibitionsApi } from '../../core/exhibitions-api';
import { PendingOrder, isOffline, pendingKey, readPending, writePending } from './offline-orders';

/** How often waiting orders are tried while some wait (besides the moment the phone comes online). */
const RETRY_MS = 30_000;

/**
 * Sends the orders that wait on this phone, oldest first, as soon as it is online: when the phone says
 * so, every 30 seconds while any wait, and when staff press Send now. An order the server refuses
 * keeps the reason and waits for staff; nothing is thrown away on its own.
 */
@Injectable({ providedIn: 'root' })
export class OfflineOrdersService implements OnDestroy {
  private readonly api = inject(ExhibitionsApi);
  private readonly auth = inject(AuthService);
  private readonly snack = inject(MatSnackBar);
  private readonly list = signal<PendingOrder[]>([]);
  private sending = false;
  private round: Promise<void> | null = null;
  private timer: ReturnType<typeof setInterval> | null = null;
  private readonly onOnline = () => void this.sendAll();

  /** The orders waiting on this phone for the signed-in staff login. */
  readonly pending = this.list.asReadonly();
  readonly count = computed(() => this.list().length);
  /** Whether the browser says it has no network now. */
  readonly offline = signal(typeof navigator !== 'undefined' && navigator.onLine === false);

  constructor() {
    if (typeof window !== 'undefined') {
      window.addEventListener('online', this.onOnline);
      window.addEventListener('online', () => this.offline.set(false));
      window.addEventListener('offline', () => this.offline.set(true));
    }
    effect(() => {
      const u = this.auth.user();
      this.list.set(u ? readPending(localStorage, pendingKey(u.id)) : []);
      if (u) void this.sendAll();
    });
    effect(() => {
      const waiting = this.count() > 0;
      if (waiting && !this.timer) this.timer = setInterval(() => void this.sendAll(), RETRY_MS);
      if (!waiting && this.timer) {
        clearInterval(this.timer);
        this.timer = null;
      }
    });
  }

  ngOnDestroy(): void {
    if (this.timer) clearInterval(this.timer);
    window.removeEventListener('online', this.onOnline);
  }

  private key(): string {
    const u = this.auth.user();
    return u ? pendingKey(u.id) : '';
  }

  private save(list: PendingOrder[]): boolean {
    const key = this.key();
    if (!key) return false;
    const ok = writePending(localStorage, key, list);
    if (ok) this.list.set(list);
    return ok;
  }

  /** Keeps an order on this phone; false when the phone has no room left (the form keeps it then). */
  add(o: PendingOrder): boolean {
    return this.save([...this.list().filter((x) => x.ref !== o.ref), o]);
  }

  remove(ref: string): void {
    this.save(this.list().filter((x) => x.ref !== ref));
  }

  /** Takes a waiting order off the phone to fix it in the form; the form keeps it as its draft. */
  take(ref: string): PendingOrder | null {
    const o = this.list().find((x) => x.ref === ref) ?? null;
    if (o) this.remove(ref);
    return o;
  }

  /**
   * Sends what waits, one at a time; stops at the first order that cannot reach the server. A call
   * while a round is under way gets that round instead of starting another.
   */
  sendAll(): Promise<void> {
    if (this.round) return this.round;
    if (!this.list().length || !this.auth.user()) return Promise.resolve();
    this.round = (async () => {
      this.sending = true;
      try {
        for (const o of [...this.list()]) {
          if (o.error) continue; // refused before: waits for staff
          const done = await this.sendOne(o);
          if (done === 'offline') break;
        }
      } finally {
        this.sending = false;
        this.round = null;
      }
    })();
    return this.round;
  }

  /** Sends one order, also one the server refused before (staff pressed Try again). */
  async retry(ref: string): Promise<void> {
    const o = this.list().find((x) => x.ref === ref);
    if (!o || this.sending) return;
    this.sending = true;
    try {
      await this.sendOne({ ...o, error: '' });
    } finally {
      this.sending = false;
    }
  }

  private async sendOne(o: PendingOrder): Promise<'sent' | 'refused' | 'offline'> {
    try {
      const saved = await firstValueFrom(this.post(o));
      this.remove(o.ref);
      const who = saved.customer?.name || o.customer?.name || o.newCustomer?.name || 'the customer';
      this.snack.open(
        `Order ${saved.number} for ${who}, saved on the phone, is now in the portal.`,
        'OK',
        {
          duration: 6000,
        },
      );
      return 'sent';
    } catch (e) {
      if (isOffline(e)) return 'offline';
      const why = (await toApiError(e)).message;
      this.save(this.list().map((x) => (x.ref === o.ref ? { ...x, error: why } : x)));
      return 'refused';
    }
  }

  private post(o: PendingOrder): Observable<ExOrder> {
    const customerId$: Observable<number> = o.customer
      ? of(o.customer.id)
      : this.api
          .addCustomer({
            name: o.newCustomer!.name,
            country_code: o.newCustomer!.country_code,
            mobile: o.newCustomer!.mobile,
            exhibition_id: o.exhibitionId,
            city: '',
            shop_name: '',
            customer_type: '',
            whatsapp_consent: false,
          })
          .pipe(
            switchMap((c) => {
              // Found or made: the order goes to that customer from now on, even if a later step fails.
              this.save(
                this.list().map((x) =>
                  x.ref === o.ref ? { ...x, customer: c, newCustomer: null } : x,
                ),
              );
              return of(c.id);
            }),
          );
    return customerId$.pipe(
      switchMap((customer_id) =>
        this.api.createOrder(o.exhibitionId, {
          customer_id,
          notes: o.notes,
          lines: o.lines,
          send_whatsapp: o.sendWhatsApp,
          client_ref: o.ref,
        }),
      ),
    );
  }
}
