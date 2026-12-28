import { TestBed } from '@angular/core/testing';
import { MatSnackBar } from '@angular/material/snack-bar';
import { SwUpdate, VersionEvent } from '@angular/service-worker';
import { Subject } from 'rxjs';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AppUpdateService, UPDATE_CHECK_EVERY_MS } from './app-update.service';

function setup(enabled = true) {
  const versionUpdates = new Subject<VersionEvent>();
  const unrecoverable = new Subject<{ type: 'UNRECOVERABLE_STATE'; reason: string }>();
  const action = new Subject<void>();
  const sw = {
    isEnabled: enabled,
    versionUpdates,
    unrecoverable,
    checkForUpdate: vi.fn(() => Promise.resolve(false)),
    activateUpdate: vi.fn(() => Promise.resolve(true)),
  };
  const snack = { open: vi.fn(() => ({ onAction: () => action })) };
  TestBed.resetTestingModule();
  TestBed.configureTestingModule({
    providers: [
      { provide: SwUpdate, useValue: sw },
      { provide: MatSnackBar, useValue: snack },
    ],
  });
  const svc = TestBed.inject(AppUpdateService);
  const reload = vi.spyOn(svc, 'reload').mockImplementation(() => undefined);
  return { svc, sw, snack, action, reload, versionUpdates, unrecoverable };
}

const ready = {
  type: 'VERSION_READY',
  currentVersion: { hash: 'a' },
  latestVersion: { hash: 'b' },
} as VersionEvent;

describe('AppUpdateService', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it('offers a reload when a new version is ready, and reloads only when asked', async () => {
    const t = setup();
    t.versionUpdates.next(ready);
    expect(t.snack.open).toHaveBeenCalledWith('A new version of the portal is ready.', 'Reload', {
      duration: 0,
    });
    expect(t.reload).not.toHaveBeenCalled();
    t.action.next();
    await vi.waitFor(() => expect(t.reload).toHaveBeenCalled());
    expect(t.sw.activateUpdate).toHaveBeenCalled();
  });

  it('asks only once', () => {
    const t = setup();
    t.versionUpdates.next(ready);
    t.versionUpdates.next(ready);
    expect(t.snack.open).toHaveBeenCalledTimes(1);
  });

  it('ignores other version events', () => {
    const t = setup();
    t.versionUpdates.next({ type: 'VERSION_DETECTED', version: { hash: 'b' } } as VersionEvent);
    expect(t.snack.open).not.toHaveBeenCalled();
  });

  it('reloads at once when the cached copy is broken', () => {
    const t = setup();
    t.unrecoverable.next({ type: 'UNRECOVERABLE_STATE', reason: 'gone' });
    expect(t.reload).toHaveBeenCalled();
  });

  it('checks for a new version now and then, and when the app is shown', () => {
    const t = setup();
    vi.advanceTimersByTime(UPDATE_CHECK_EVERY_MS);
    expect(t.sw.checkForUpdate).toHaveBeenCalledTimes(1);
    document.dispatchEvent(new Event('visibilitychange'));
    expect(t.sw.checkForUpdate).toHaveBeenCalledTimes(
      document.visibilityState === 'visible' ? 2 : 1,
    );
  });

  it('does nothing without a service worker (development, unsupported browsers)', () => {
    const t = setup(false);
    vi.advanceTimersByTime(UPDATE_CHECK_EVERY_MS * 2);
    expect(t.sw.checkForUpdate).not.toHaveBeenCalled();
  });
});
