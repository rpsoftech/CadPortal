import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Injectable, computed, inject, signal } from '@angular/core';
import { Router } from '@angular/router';
import { Observable, catchError, map, of, tap } from 'rxjs';
import { LoginResponse, User } from './models';

export type Role = 'admin' | 'designer' | 'production' | 'reception';

interface Session {
  token: string;
  expiresAt: string;
  user: User;
}

const STORAGE_KEY = 'cadportal.session';

/**
 * Signed-in state. The session (token + user) lives in sessionStorage, so it ends
 * with the browser tab. The UI uses the role only to hide controls; the server
 * checks the token and role on every request.
 */
@Injectable({ providedIn: 'root' })
export class AuthService {
  private readonly http = inject(HttpClient);
  private readonly router = inject(Router);

  private readonly session = signal<Session | null>(read());
  private verified: Promise<boolean> | null = null;

  readonly user = computed(() => this.session()?.user ?? null);
  readonly token = computed(() => this.session()?.token ?? null);
  /** When the current token runs out (ISO time), or null when signed out. */
  readonly expiresAt = computed(() => this.session()?.expiresAt ?? null);
  readonly role = computed<Role | null>(() => this.user()?.role ?? null);
  readonly isAuthenticated = computed(() => this.session() !== null);
  /** Can change designs, seats and CAD files, and see costing. */
  readonly canEdit = computed(() => this.role() === 'admin' || this.role() === 'designer');
  readonly isAdmin = computed(() => this.role() === 'admin');
  /** Works at exhibitions: visitors, customers and exhibition orders (admin, designer, reception). */
  readonly canStall = computed(
    () => this.role() === 'admin' || this.role() === 'designer' || this.role() === 'reception',
  );
  /** Stall staff only: no catalog screens, CAD files, costing or production orders. */
  readonly isReception = computed(() => this.role() === 'reception');

  login(email: string, password: string): Observable<User> {
    return this.http.post<LoginResponse>('/api/v1/auth/login', { email, password }).pipe(
      tap((r) => this.start(r)),
      map((r) => r.user),
    );
  }

  /**
   * Renews this login while it is in use: a new token for the same login, ending later (the server caps how
   * long a login can be kept going). A 401 here is handled like any other by the interceptor.
   */
  renew(): Observable<void> {
    return this.http.post<LoginResponse>('/api/v1/auth/refresh', null).pipe(
      tap((r) => {
        if (this.session()) this.start(r);
      }),
      map(() => undefined),
    );
  }

  /** Changing the password invalidates the old token, so the server returns a new one. */
  changePassword(currentPassword: string, newPassword: string): Observable<User> {
    return this.http
      .post<LoginResponse>('/api/v1/auth/change-password', {
        current_password: currentPassword,
        new_password: newPassword,
      })
      .pipe(
        tap((r) => this.start(r)),
        map((r) => r.user),
      );
  }

  /**
   * Confirms the stored session with the server once per page load (a user may have
   * been disabled or had their role changed since the tab last talked to the API).
   * Resolves false only when the server rejects the token (401).
   */
  verifyOnce(): Promise<boolean> {
    this.verified ??= new Promise<boolean>((resolve) => {
      this.http
        .get<User>('/api/v1/auth/me')
        .pipe(
          tap((u) => this.session.update((s) => (s ? { ...s, user: u } : s))),
          map(() => true),
          // Only a 401 means the session is dead. A 503 or a network error means the server
          // could not answer right now; keep the session and let the page show the error.
          catchError((e: unknown) => of(!(e instanceof HttpErrorResponse && e.status === 401))),
        )
        .subscribe((ok) => resolve(ok));
    });
    return this.verified;
  }

  /** Signs out on purpose. */
  logout(): void {
    this.endOnServer();
    this.clear();
    void this.router.navigate(['/login']);
  }

  /** The server rejected our token: drop the session and go to the login page. */
  expire(): void {
    if (!this.session()) return;
    const returnUrl = this.router.url;
    this.clear();
    void this.router.navigate(['/login'], {
      queryParams: returnUrl && returnUrl !== '/login' ? { returnUrl } : {},
    });
  }

  /**
   * No activity for the idle period: sign out and say why on the login page. `serverEnded` is for when the
   * server itself said the login went idle, so there is nothing left to end there.
   */
  expireIdle(serverEnded = false): void {
    if (!this.session()) return;
    const returnUrl = this.router.url;
    if (!serverEnded) this.endOnServer();
    this.clear();
    void this.router.navigate(['/login'], {
      queryParams: {
        reason: 'idle',
        ...(returnUrl && returnUrl !== '/login' ? { returnUrl } : {}),
      },
    });
  }

  /**
   * Tells the server to end this login, so a copy of the token stops working too. It must be called before
   * the token is dropped (the request picks it up when it is sent). Best effort: if it fails, the tab signs out
   * anyway and the server's idle limit ends the login later.
   */
  private endOnServer(): void {
    if (!this.session()) return;
    this.http
      .post('/api/v1/auth/logout', null)
      .pipe(catchError(() => of(null)))
      .subscribe();
  }

  private start(r: LoginResponse): void {
    const s: Session = { token: r.token, expiresAt: r.expires_at, user: r.user };
    this.session.set(s);
    this.verified = Promise.resolve(true);
    try {
      sessionStorage.setItem(STORAGE_KEY, JSON.stringify(s));
    } catch {
      /* storage unavailable: keep the session in memory only */
    }
  }

  private clear(): void {
    this.session.set(null);
    this.verified = null;
    try {
      sessionStorage.removeItem(STORAGE_KEY);
    } catch {
      /* ignore */
    }
  }
}

function read(): Session | null {
  try {
    const raw = sessionStorage.getItem(STORAGE_KEY);
    if (!raw) return null;
    const s = JSON.parse(raw) as Session;
    if (!s?.token || !s.user?.role || Date.parse(s.expiresAt) <= Date.now()) {
      sessionStorage.removeItem(STORAGE_KEY);
      return null;
    }
    return s;
  } catch {
    return null;
  }
}
