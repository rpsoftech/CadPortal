import { provideHttpClient, withInterceptors } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { authInterceptor } from './auth.interceptor';
import { AuthService } from './auth.service';
import { ACTIVITY_KEY } from './idle.service';
import { LoginResponse } from './models';
import {
  RENEW_LEAD_MS,
  SessionRenewService,
  activeEnough,
  renewDelayMs,
} from './session-renew.service';

const HOUR = 3_600_000;
const user = {
  id: 1,
  email: 'a@b.co',
  name: 'A',
  role: 'designer' as const,
  active: true,
  last_login_at: null,
  created_at: '2026-10-20T00:00:00Z',
};
const answer = (token: string, inMs: number): LoginResponse => ({
  token,
  expires_at: new Date(Date.now() + inMs).toISOString(),
  user,
});

describe('renewDelayMs', () => {
  it('renews ten minutes before the end', () => {
    expect(renewDelayMs(8 * HOUR, 0)).toBe(8 * HOUR - RENEW_LEAD_MS);
  });
  it('renews halfway when less than twenty minutes are left', () => {
    expect(renewDelayMs(10 * 60_000, 0)).toBe(5 * 60_000);
  });
  it('never sooner than five seconds', () => {
    expect(renewDelayMs(2_000, 0)).toBe(5_000);
  });
});

describe('activeEnough', () => {
  it('counts activity within the idle timeout', () => {
    expect(activeEnough(1_000, 1_000 + 239 * 60_000, 240)).toBe(true);
    expect(activeEnough(1_000, 1_000 + 241 * 60_000, 240)).toBe(false);
    expect(activeEnough(null, 1_000, 240)).toBe(false);
  });
  it('renews every tab when there is no idle timeout', () => {
    expect(activeEnough(null, 1_000, 0)).toBe(true);
  });
});

describe('SessionRenewService', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    sessionStorage.clear();
    localStorage.clear();
    TestBed.resetTestingModule();
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        provideHttpClient(withInterceptors([authInterceptor])),
        provideHttpClientTesting(),
      ],
    });
    vi.spyOn(TestBed.inject(Router), 'navigate').mockResolvedValue(true);
  });
  afterEach(() => {
    TestBed.inject(HttpTestingController).verify();
    vi.useRealTimers();
  });

  function signIn(idleMinutes: number, tokenLifeMs = HOUR) {
    TestBed.inject(SessionRenewService);
    const auth = TestBed.inject(AuthService);
    const http = TestBed.inject(HttpTestingController);
    auth.login('a@b.co', 'x').subscribe();
    http.expectOne('/api/v1/auth/login').flush(answer('t1', tokenLifeMs));
    TestBed.tick();
    http.expectOne('/api/v1/auth/config').flush({ idle_timeout_minutes: idleMinutes });
    return { auth, http };
  }

  it('renews an active login before its token runs out, with the current token', () => {
    const { auth, http } = signIn(240);
    vi.advanceTimersByTime(HOUR - RENEW_LEAD_MS - 1_000);
    http.expectNone('/api/v1/auth/refresh');
    localStorage.setItem(ACTIVITY_KEY, String(Date.now()));
    vi.advanceTimersByTime(1_000);
    const req = http.expectOne('/api/v1/auth/refresh');
    expect(req.request.headers.get('Authorization')).toBe('Bearer t1');
    req.flush(answer('t2', 8 * HOUR));
    TestBed.tick();
    expect(auth.token()).toBe('t2');
    expect(JSON.parse(sessionStorage.getItem('cadportal.session')!).token).toBe('t2');
  });

  it('does not renew a login nobody is using, and tries again once they are back', () => {
    const { auth, http } = signIn(30);
    localStorage.setItem(ACTIVITY_KEY, String(Date.now() - 2 * HOUR));
    vi.advanceTimersByTime(HOUR - RENEW_LEAD_MS);
    http.expectNone('/api/v1/auth/refresh');
    localStorage.setItem(ACTIVITY_KEY, String(Date.now()));
    vi.advanceTimersByTime(60_000);
    http.expectOne('/api/v1/auth/refresh').flush(answer('t2', 8 * HOUR));
    TestBed.tick();
    expect(auth.token()).toBe('t2');
  });

  it('stops once the server no longer moves the end (the maximum)', () => {
    const { auth, http } = signIn(0);
    vi.advanceTimersByTime(HOUR - RENEW_LEAD_MS);
    const same = auth.expiresAt()!;
    http.expectOne('/api/v1/auth/refresh').flush({ token: 't2', expires_at: same, user });
    TestBed.tick();
    vi.advanceTimersByTime(RENEW_LEAD_MS - 1);
    http.expectNone('/api/v1/auth/refresh');
  });

  it('tries again after a failure that is not a sign-out', () => {
    const { http } = signIn(0);
    vi.advanceTimersByTime(HOUR - RENEW_LEAD_MS);
    http
      .expectOne('/api/v1/auth/refresh')
      .flush({ error: 'down' }, { status: 503, statusText: 'Unavailable' });
    vi.advanceTimersByTime(60_000);
    http.expectOne('/api/v1/auth/refresh').flush(answer('t2', 8 * HOUR));
  });

  it('stops after signing out', () => {
    const { auth, http } = signIn(0);
    auth.logout();
    http.expectOne('/api/v1/auth/logout').flush(null);
    TestBed.tick();
    vi.advanceTimersByTime(2 * HOUR);
    http.expectNone('/api/v1/auth/refresh');
  });
});
