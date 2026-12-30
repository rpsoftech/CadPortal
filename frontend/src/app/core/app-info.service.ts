import { HttpClient } from '@angular/common/http';
import { Injectable, computed, effect, inject, signal } from '@angular/core';
import { Observable, catchError, map, of, shareReplay } from 'rxjs';
import { AuthService } from './auth.service';

/** Modules that Settings can turn off; the catalog, master data, users and settings are always on. */
export type ModuleKey = 'orders' | 'costing' | 'exhibitions';

export interface AppInfo {
  firm_name: string;
  firm_short_name: string;
  modules: Partial<Record<ModuleKey, boolean>>;
}

const DEFAULT_INFO: AppInfo = {
  firm_name: 'Golden Oak Jewels LLP',
  firm_short_name: 'Golden Oak',
  modules: {},
};

/**
 * The firm's name and which modules are on, from Settings. Read once after sign-in and again after
 * Settings are saved. Until it arrives (or when it cannot be read) everything shows: the server
 * still refuses a module that is off.
 */
@Injectable({ providedIn: 'root' })
export class AppInfoService {
  private readonly http = inject(HttpClient);
  private readonly auth = inject(AuthService);
  private readonly info = signal<AppInfo>(DEFAULT_INFO);
  private loading: Observable<AppInfo> | null = null;

  readonly firmName = computed(() => this.info().firm_name || DEFAULT_INFO.firm_name);
  readonly firmShort = computed(() => this.info().firm_short_name || DEFAULT_INFO.firm_short_name);

  constructor() {
    effect(() => {
      if (this.auth.user()) this.load().subscribe();
      else {
        this.loading = null;
        this.info.set(DEFAULT_INFO);
      }
    });
  }

  /** Whether a module is on; a module the server did not name counts as on. */
  on(m: ModuleKey): boolean {
    return this.info().modules[m] !== false;
  }

  /** The settings as the server has them now; loaded once and shared. */
  load(): Observable<AppInfo> {
    this.loading ??= this.http.get<AppInfo>('/api/v1/app-info').pipe(
      map((i) => {
        this.info.set(i);
        return i;
      }),
      catchError(() => {
        this.loading = null;
        return of(this.info());
      }),
      shareReplay(1),
    );
    return this.loading;
  }

  /** Reads the settings again, after they were saved. */
  reload(): void {
    this.loading = null;
    this.load().subscribe();
  }
}
