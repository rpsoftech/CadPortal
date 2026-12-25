import { HttpClient } from '@angular/common/http';
import { Component, effect, inject, signal } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { FormControl, ReactiveFormsModule } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatProgressBarModule } from '@angular/material/progress-bar';
import { MatSnackBar } from '@angular/material/snack-bar';
import { RouterLink } from '@angular/router';
import { toApiError } from '../../core/errors';

export interface PortalSettings {
  otp_template: string;
  welcome_template: string;
  contact_name: string;
  contact_numbers: string;
  send_interval_seconds: number;
  built_in: { otp_template: string; welcome_template: string };
  placeholders: { tag: string; meaning: string; example: string }[];
  whatsapp_api_url: string;
  whatsapp_token_set: boolean;
  whatsapp_token_last4: string;
  public_base_url: string;
  env_whatsapp: boolean;
  env_public_base_url: string;
}

/**
 * Admin settings that change without a server restart: the WhatsApp HTTP API 2 server and token, and the
 * portal's public address for visitor QR links. The token is stored encrypted and never shown again.
 * Each exhibition keeps its own name, dates, visitor form and group link on its own page.
 */
@Component({
  selector: 'app-settings',
  imports: [
    ReactiveFormsModule,
    RouterLink,
    MatButtonModule,
    MatFormFieldModule,
    MatInputModule,
    MatProgressBarModule,
  ],
  template: `
    <div class="page narrow">
      <h1>Settings</h1>
      @if (settings.isLoading()) {
        <mat-progress-bar mode="indeterminate" aria-label="Loading settings" />
      }
      @if (settings.value(); as s) {
        <form class="col" (submit)="$event.preventDefault(); save()">
          <h2>WhatsApp</h2>
          <p class="muted">Order slips go through your WhatsApp HTTP API 2 server.</p>
          <mat-form-field appearance="outline">
            <mat-label>WhatsApp server address</mat-label>
            <input
              matInput
              [formControl]="waUrl"
              placeholder="https://wa.example.com"
              autocomplete="off"
            />
            <mat-hint>Without /v1</mat-hint>
          </mat-form-field>
          <mat-form-field appearance="outline">
            <mat-label>WhatsApp token</mat-label>
            <input matInput type="password" [formControl]="waToken" autocomplete="new-password" />
            <mat-hint>
              @if (s.whatsapp_token_set) {
                A token is saved (ends {{ s.whatsapp_token_last4 }}). Type a new one to replace it.
              } @else {
                No token saved{{ s.env_whatsapp ? '; the server setting is used' : '' }}.
              }
            </mat-hint>
          </mat-form-field>
          @if (s.whatsapp_token_set) {
            <button matButton type="button" class="left" (click)="clearToken()">
              Remove the saved token
            </button>
          }

          <h2>Default WhatsApp messages</h2>
          <p class="muted">
            Used by every exhibition that has no wording of its own (set on the exhibition's
            WhatsApp messages tab). Empty uses the portal's wording shown in the box.
          </p>
          <mat-form-field appearance="outline">
            <mat-label>OTP message</mat-label>
            <textarea
              matInput
              rows="3"
              [formControl]="otp"
              [placeholder]="s.built_in.otp_template"
            ></textarea>
          </mat-form-field>
          <mat-form-field appearance="outline">
            <mat-label>Welcome message after a visit</mat-label>
            <textarea
              matInput
              rows="6"
              [formControl]="welcome"
              [placeholder]="s.built_in.welcome_template"
            ></textarea>
          </mat-form-field>
          <p class="muted">
            Tags:
            @for (p of s.placeholders; track p.tag) {
              <code>{{ p.tag }}</code> {{ p.meaning }}{{ $last ? '' : ',' }}
            }
          </p>
          <mat-form-field appearance="outline">
            <mat-label>Contact card name</mat-label>
            <input matInput [formControl]="cardName" />
          </mat-form-field>
          <mat-form-field appearance="outline">
            <mat-label>Contact card numbers</mat-label>
            <input
              matInput
              [formControl]="cardNumbers"
              placeholder="+91 98765 43210, +91 98765 43211"
            />
            <mat-hint
              >Up to 3, with the country code. Sent as a contact after the welcome.</mat-hint
            >
          </mat-form-field>
          <mat-form-field appearance="outline">
            <mat-label>Pause between queued messages (seconds)</mat-label>
            <input matInput type="number" min="5" max="600" [formControl]="interval" />
            <mat-hint
              >Welcome messages, contact cards and design lists go one at a time. Default
              20.</mat-hint
            >
          </mat-form-field>

          <h2>Portal address</h2>
          <mat-form-field appearance="outline">
            <mat-label>Public address of this portal</mat-label>
            <input
              matInput
              [formControl]="baseUrl"
              placeholder="https://staging.example.com"
              autocomplete="off"
            />
            <mat-hint>
              Used in visitor form links and QR codes.{{
                s.env_public_base_url ? ' Empty uses ' + s.env_public_base_url + '.' : ''
              }}
            </mat-hint>
          </mat-form-field>
          @if (error()) {
            <div class="error-box" role="alert">{{ error() }}</div>
          }
          <div class="row">
            <button matButton="filled" type="submit" [disabled]="busy()">Save</button>
          </div>
        </form>
        <h2>Staff</h2>
        <p>
          Staff logins are made on the <a routerLink="/users">Users</a> page. Give stall staff the
          Reception role: they see exhibitions, customers and orders, and designs with their gross
          weights, but no CAD files, costing or net weights.
        </p>
        <p class="muted">
          Each exhibition keeps its own name, dates, visitor form and group link on its own page.
        </p>
      }
    </div>
  `,
  styles: `
    .narrow {
      max-width: 640px;
    }
    .col {
      display: flex;
      flex-direction: column;
      gap: 8px;
    }
    .left {
      align-self: flex-start;
    }
  `,
})
export class SettingsComponent {
  private readonly http = inject(HttpClient);
  private readonly snack = inject(MatSnackBar);
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  protected readonly waUrl = new FormControl('', { nonNullable: true });
  protected readonly waToken = new FormControl('', { nonNullable: true });
  protected readonly baseUrl = new FormControl('', { nonNullable: true });
  protected readonly otp = new FormControl('', { nonNullable: true });
  protected readonly welcome = new FormControl('', { nonNullable: true });
  protected readonly cardName = new FormControl('', { nonNullable: true });
  protected readonly cardNumbers = new FormControl('', { nonNullable: true });
  protected readonly interval = new FormControl(20, { nonNullable: true });
  protected readonly settings = rxResource({
    stream: () => this.http.get<PortalSettings>('/api/v1/settings'),
  });

  constructor() {
    effect(() => {
      const s = this.settings.value();
      if (s) this.fill(s);
    });
  }

  private fill(s: PortalSettings): void {
    this.waUrl.setValue(s.whatsapp_api_url);
    this.baseUrl.setValue(s.public_base_url);
    this.waToken.setValue('');
    this.otp.setValue(s.otp_template);
    this.welcome.setValue(s.welcome_template);
    this.cardName.setValue(s.contact_name);
    this.cardNumbers.setValue(s.contact_numbers);
    this.interval.setValue(s.send_interval_seconds);
  }

  private put(body: Record<string, string | number>): void {
    this.busy.set(true);
    this.error.set('');
    this.http.put<PortalSettings>('/api/v1/settings', body).subscribe({
      next: (s) => {
        this.fill(s);
        this.settings.set(s);
        this.busy.set(false);
        this.snack.open('Settings saved', 'OK', { duration: 3000 });
      },
      error: async (e) => {
        this.error.set((await toApiError(e)).message);
        this.busy.set(false);
      },
    });
  }

  save(): void {
    const body: Record<string, string | number> = {
      whatsapp_api_url: this.waUrl.value.trim(),
      public_base_url: this.baseUrl.value.trim(),
      otp_template: this.otp.value,
      welcome_template: this.welcome.value,
      contact_name: this.cardName.value,
      contact_numbers: this.cardNumbers.value,
      send_interval_seconds: Number(this.interval.value) || 0,
    };
    if (this.waToken.value.trim()) body['whatsapp_api_token'] = this.waToken.value.trim();
    this.put(body);
  }

  clearToken(): void {
    this.put({ whatsapp_api_token: '' });
  }
}
