import { Component, ElementRef, Injector, effect, inject, signal, viewChild } from '@angular/core';
import { Title } from '@angular/platform-browser';
import { MatButtonModule } from '@angular/material/button';
import { MatDialog } from '@angular/material/dialog';
import { MatMenuModule } from '@angular/material/menu';
import { MatSnackBar } from '@angular/material/snack-bar';
import { MatToolbarModule } from '@angular/material/toolbar';
import { NavigationEnd, Router, RouterLink, RouterOutlet } from '@angular/router';
import { filter } from 'rxjs';
import { AppInfoService } from './core/app-info.service';
import { AuthService } from './core/auth.service';
import { BrandService } from './core/brand.service';
import { AppUpdateService } from './core/app-update.service';
import { IdleService } from './core/idle.service';
import { SessionRenewService } from './core/session-renew.service';
import { ChangePasswordDialogComponent } from './shared/change-password-dialog.component';

/** The page part of an address: no query or fragment. */
export function pagePath(url: string): string {
  return url.split(/[?#]/)[0];
}

@Component({
  selector: 'app-root',
  imports: [RouterOutlet, RouterLink, MatToolbarModule, MatButtonModule, MatMenuModule],
  template: `
    <a class="skip-link" href="#main" (click)="skipToContent($event)">Skip to content</a>
    <header>
      <mat-toolbar>
        <a routerLink="/" class="brand" [attr.aria-label]="brand.name() + ', home'">
          @if (brand.mark(); as src) {
            <img [src]="src" alt="" class="brand-mark" />
          }
          <span [class.with-mark]="brand.mark()">{{ brand.shortName() }}</span>
        </a>
        @if (auth.user(); as u) {
          <nav class="links" aria-label="Main">
            @if (!auth.isReception() && appInfo.on('orders')) {
              <a matButton routerLink="/orders">Orders</a>
            }
            @if (auth.canStall() && appInfo.on('exhibitions')) {
              <a matButton routerLink="/exhibitions">Exhibitions</a>
              <a matButton routerLink="/customers">Customers</a>
            }
            @if (auth.canStall()) {
              <a matButton routerLink="/billing">Billing</a>
            }
            @if (auth.canEdit()) {
              @if (appInfo.on('costing')) {
                <a matButton routerLink="/costing-sheets">Costing sheets</a>
              }
              <a matButton routerLink="/removed">Removed</a>
            }
            @if (auth.isAdmin()) {
              <a matButton routerLink="/master-data">Master data</a>
              <a matButton routerLink="/users">Users</a>
              @if (appInfo.on('chatbot')) {
                <a matButton routerLink="/chatbot">Chat bot</a>
              }
              <a matButton routerLink="/settings">Settings</a>
              <a matButton routerLink="/audit">Audit</a>
              <a matButton routerLink="/backups">Backups</a>
            }
          </nav>
          <!-- On a phone the links do not fit beside the account button, so they live in a menu. -->
          <button matButton class="nav-menu" [matMenuTriggerFor]="nav">Menu</button>
          <mat-menu #nav="matMenu">
            @if (!auth.isReception() && appInfo.on('orders')) {
              <a mat-menu-item routerLink="/orders">Orders</a>
            }
            @if (auth.canStall() && appInfo.on('exhibitions')) {
              <a mat-menu-item routerLink="/exhibitions">Exhibitions</a>
              <a mat-menu-item routerLink="/customers">Customers</a>
            }
            @if (auth.canStall()) {
              <a mat-menu-item routerLink="/billing">Billing</a>
            }
            @if (auth.canEdit()) {
              @if (appInfo.on('costing')) {
                <a mat-menu-item routerLink="/costing-sheets">Costing sheets</a>
              }
              <a mat-menu-item routerLink="/removed">Removed</a>
            }
            @if (auth.isAdmin()) {
              <a mat-menu-item routerLink="/master-data">Master data</a>
              <a mat-menu-item routerLink="/users">Users</a>
              @if (appInfo.on('chatbot')) {
                <a mat-menu-item routerLink="/chatbot">Chat bot</a>
              }
              <a mat-menu-item routerLink="/settings">Settings</a>
              <a mat-menu-item routerLink="/audit">Audit</a>
              <a mat-menu-item routerLink="/backups">Backups</a>
            }
          </mat-menu>
          <span class="spacer"></span>
          <button
            matButton="outlined"
            class="account"
            [matMenuTriggerFor]="menu"
            [attr.aria-label]="'Account menu, ' + (u.name || u.email) + ', ' + u.role"
          >
            {{ u.name || u.email }} · {{ u.role }}
          </button>
          <mat-menu #menu="matMenu">
            <div class="menu-id muted">{{ u.email }}</div>
            <button mat-menu-item (click)="changePassword()">Change password</button>
            <button mat-menu-item (click)="auth.logout()">Sign out</button>
          </mat-menu>
        }
      </mat-toolbar>
    </header>
    <main id="main" #main tabindex="-1">
      <router-outlet />
    </main>
    <!-- Announces the new page after a route change (the tab title alone is not read out). -->
    <div class="sr-only" role="status" aria-live="polite" aria-atomic="true">
      {{ announcement() }}
    </div>
  `,
  styles: `
    .brand {
      display: inline-flex;
      align-items: center;
      gap: 10px;
      letter-spacing: 0.12em;
      text-transform: uppercase;
      color: inherit;
      text-decoration: none;
      font-weight: 600;
      font-size: 1.2rem;
      margin-right: 12px;
    }
    .brand-mark {
      height: 36px;
      width: auto;
    }
    .spacer {
      flex: 1;
    }
    .links {
      display: flex;
    }
    .nav-menu {
      display: none;
    }
    .account {
      flex: 0 1 auto;
      min-width: 0;
      max-width: 55vw;
    }
    .account ::ng-deep .mdc-button__label {
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }
    /* The smallest phones: the name would push the bar past the screen, so the brand shows only its mark. */
    @media (max-width: 400px) {
      .brand .with-mark {
        display: none;
      }
      .account {
        max-width: 48vw;
      }
    }
    @media (max-width: 1200px) {
      .links {
        display: none;
      }
      .nav-menu {
        display: inline-flex;
      }
      .brand {
        font-size: 1.05rem;
        margin-right: 0;
      }
    }
    .menu-id {
      padding: 8px 16px;
      font-size: 0.85rem;
    }
  `,
})
export class App {
  protected readonly auth = inject(AuthService);
  protected readonly appInfo = inject(AppInfoService);
  protected readonly brand = inject(BrandService);
  private readonly router = inject(Router);
  private readonly title = inject(Title);
  private readonly main = viewChild.required<ElementRef<HTMLElement>>('main');
  protected readonly announcement = signal('');
  private readonly dialog = inject(MatDialog);
  private readonly snack = inject(MatSnackBar);
  /** Instantiated here so the idle sign-out watches every signed-in screen. */
  private readonly idle = inject(IdleService);
  /** Instantiated here so an installed app offers to reload into a new deploy. */
  private readonly updates = inject(AppUpdateService);
  /** Instantiated here so a login in use is renewed before its token runs out, on every screen. */
  private readonly renewal = inject(SessionRenewService);
  private readonly injector = inject(Injector);

  constructor() {
    this.brand.load();
    // Orders kept on a stall phone without internet are sent from any screen. The sender is loaded only
    // for stall staff once signed in, so it stays out of the first download.
    let phoneOrders = false;
    effect(() => {
      if (phoneOrders || !this.auth.user() || !this.auth.canStall()) return;
      phoneOrders = true;
      void import('./features/exhibitions/offline-orders.service').then((m) =>
        this.injector.get(m.OfflineOrdersService),
      );
    });
    // After a route change, move focus to the page heading and announce the page title, so keyboard and
    // screen-reader users start at the top of the new page instead of on a link that no longer exists.
    let first = true;
    let lastPath = '';
    this.router.events.pipe(filter((e) => e instanceof NavigationEnd)).subscribe((e) => {
      const path = pagePath(e.urlAfterRedirects);
      const samePage = path === lastPath;
      lastPath = path;
      // The first page of a visit is read from the top anyway (and the sign-in field takes focus itself).
      if (first) {
        first = false;
        this.announcement.set(this.title.getTitle());
        return;
      }
      // A screen that keeps its filters in the address (the catalog) changes only the query: it is the
      // same page, so focus stays in the filter being changed and the page does not jump to the top
      // (Keyur, Dec 27: changing a filter felt like the page reloading).
      if (samePage) return;
      this.announcement.set('');
      setTimeout(() => {
        this.announcement.set(this.title.getTitle());
        this.focusHeading();
      });
    });
  }

  /** Focuses the first h1 of the page; some pages draw it after their data arrives, so wait for it briefly. */
  private focusHeading(): void {
    const main = this.main().nativeElement;
    const focus = (): boolean => {
      const h1 = main.querySelector<HTMLElement>('h1');
      if (!h1) return false;
      h1.setAttribute('tabindex', '-1');
      h1.focus({ preventScroll: false });
      return true;
    };
    if (focus()) return;
    main.focus({ preventScroll: true });
    const watcher = new MutationObserver(() => {
      if (document.activeElement === main && focus()) watcher.disconnect();
    });
    watcher.observe(main, { childList: true, subtree: true });
    setTimeout(() => watcher.disconnect(), 3000);
  }

  protected skipToContent(e: Event): void {
    e.preventDefault();
    this.main().nativeElement.focus();
  }

  protected changePassword(): void {
    this.dialog
      .open<ChangePasswordDialogComponent, void, boolean>(ChangePasswordDialogComponent, {
        width: '420px',
      })
      .afterClosed()
      .subscribe((ok) => {
        if (ok) this.snack.open('Password changed', 'OK', { duration: 3000 });
      });
  }
}
