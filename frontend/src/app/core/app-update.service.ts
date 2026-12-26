import { DestroyRef, Injectable, inject } from '@angular/core';
import { MatSnackBar } from '@angular/material/snack-bar';
import { SwUpdate } from '@angular/service-worker';
import { filter } from 'rxjs';

/** How often an installed app asks the server whether a new version was deployed (also when it is shown). */
export const UPDATE_CHECK_EVERY_MS = 10 * 60_000;

/**
 * Keeps the installed app current. The service worker serves the version it holds; when the server has a new
 * one, the worker fetches it in the background and this asks the user to reload into it. It does not reload by
 * itself, so nobody loses an order they are typing. A broken cached copy is reloaded at once.
 */
@Injectable({ providedIn: 'root' })
export class AppUpdateService {
  private readonly sw = inject(SwUpdate);
  private readonly snack = inject(MatSnackBar);
  private asked = false;

  constructor() {
    if (!this.sw.isEnabled) return;
    const subs = [
      this.sw.versionUpdates
        .pipe(filter((e) => e.type === 'VERSION_READY'))
        .subscribe(() => this.offerReload()),
      this.sw.unrecoverable.subscribe(() => this.reload()),
    ];
    const check = () => void this.sw.checkForUpdate().catch(() => undefined);
    const onVisible = () => {
      if (document.visibilityState === 'visible') check();
    };
    const timer = setInterval(check, UPDATE_CHECK_EVERY_MS);
    document.addEventListener('visibilitychange', onVisible);
    inject(DestroyRef).onDestroy(() => {
      subs.forEach((s) => s.unsubscribe());
      clearInterval(timer);
      document.removeEventListener('visibilitychange', onVisible);
    });
  }

  private offerReload(): void {
    if (this.asked) return;
    this.asked = true;
    this.snack
      .open('A new version of the portal is ready.', 'Reload', { duration: 0 })
      .onAction()
      .subscribe(() => {
        void this.sw
          .activateUpdate()
          .catch(() => undefined)
          .then(() => this.reload());
      });
  }

  /** Separate so tests can stand in for a page reload. */
  reload(): void {
    document.location.reload();
  }
}
