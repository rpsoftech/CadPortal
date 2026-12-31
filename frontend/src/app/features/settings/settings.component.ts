import { DatePipe } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import { Component, effect, inject, signal } from '@angular/core';
import { rxResource, toSignal } from '@angular/core/rxjs-interop';
import { FormControl, ReactiveFormsModule } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MatCheckboxModule } from '@angular/material/checkbox';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatProgressBarModule } from '@angular/material/progress-bar';
import { MatSelectModule } from '@angular/material/select';
import { MatSnackBar } from '@angular/material/snack-bar';
import { RouterLink } from '@angular/router';
import { toApiError } from '../../core/errors';
import { AppInfoService } from '../../core/app-info.service';
import { Brand, BrandService } from '../../core/brand.service';
import { ExhibitionsApi, WhatsAppTestResult } from '../../core/exhibitions-api';
import { BrandPicturesComponent } from './brand-pictures.component';

const KIND_LABELS: Record<string, string> = {
  otp: 'Code',
  greeting: 'Welcome',
  contact_card: 'Contact card',
  order: 'Order slip',
  liked_designs: 'Liked designs',
  top_designs: 'Top designs',
};

export interface PortalSettings {
  otp_template: string;
  welcome_template: string;
  contact_name: string;
  contact_numbers: string;
  send_interval_seconds: number;
  staff_otp_required: boolean;
  built_in: { otp_template: string; welcome_template: string };
  placeholders: { tag: string; meaning: string; example: string }[];
  whatsapp_api_url: string;
  /** v1 answers true or false per number; v2 answers the message id, which read follow-ups need. */
  whatsapp_api_version: 'v1' | 'v2';
  whatsapp_token_set: boolean;
  whatsapp_token_last4: string;
  public_base_url: string;
  env_whatsapp: boolean;
  env_public_base_url: string;
  firm_name: string;
  firm_short_name: string;
  modules: Record<string, boolean>;
  module_list: { key: string; label: string }[];
  brand: Brand;
  order_prefix: string;
  exhibition_order_prefix: string;
}

/**
 * Admin settings that change without a server restart: the WhatsApp HTTP API 2 server and token, and the
 * portal's public address for visitor QR links. The token is stored encrypted and never shown again.
 * Each exhibition keeps its own name, dates, visitor form and group link on its own page.
 */
@Component({
  selector: 'app-settings',
  imports: [
    BrandPicturesComponent,
    DatePipe,
    ReactiveFormsModule,
    RouterLink,
    MatButtonModule,
    MatCheckboxModule,
    MatFormFieldModule,
    MatInputModule,
    MatProgressBarModule,
    MatSelectModule,
  ],
  template: `
    <div class="page narrow">
      <h1>Settings</h1>
      @if (settings.isLoading()) {
        <mat-progress-bar mode="indeterminate" aria-label="Loading settings" />
      }
      @if (settings.value(); as s) {
        <form class="col" (submit)="$event.preventDefault(); save()">
          <h2>Firm</h2>
          <mat-form-field appearance="outline">
            <mat-label>Firm name</mat-label>
            <input matInput [formControl]="firmName" />
            <mat-hint>Printed on job bags, slips, bills and posters; the name of the app.</mat-hint>
          </mat-form-field>
          <mat-form-field appearance="outline">
            <mat-label>Short name in the top bar</mat-label>
            <input matInput [formControl]="firmShort" />
            <mat-hint>Also under the app's icon on a phone. Empty uses the firm name.</mat-hint>
          </mat-form-field>
          <div class="row">
            <label class="colour">
              <input type="color" [formControl]="brandColor" /> Brand colour
            </label>
            <label class="colour">
              <input type="color" [formControl]="brandText" /> Text on the brand colour
            </label>
          </div>
          <h3>Logos</h3>
          <p class="muted small">
            PNG, JPEG or WebP, at most 4 MB. A picture is saved as soon as you pick it.
          </p>
          <app-brand-pictures [brand]="pictures() ?? s.brand" (changed)="pictureChanged($event)" />

          <h2>Order numbers</h2>
          <p class="muted small">
            Letters in front of the number of new orders: letters, digits and dashes, not starting
            with a dash and not ending in a digit. Empty means the number alone. Saved orders keep
            their number, and the counting goes on.
          </p>
          <mat-form-field appearance="outline">
            <mat-label>Orders</mat-label>
            <input matInput [formControl]="orderPrefix" maxlength="10" autocomplete="off" />
            <mat-hint>Looks like {{ sample(orderPrefix.value) }}</mat-hint>
          </mat-form-field>
          <mat-form-field appearance="outline">
            <mat-label>Exhibition orders</mat-label>
            <input matInput [formControl]="exOrderPrefix" maxlength="10" autocomplete="off" />
            <mat-hint
              >Looks like {{ sample(exOrderPrefix.value) }}. Must differ from orders.</mat-hint
            >
          </mat-form-field>

          <h2>Modules</h2>
          <p class="muted small">
            A module that is off is gone from the menu for everyone, and its screens and data cannot
            be opened, even by address. Nothing is deleted: turn it on again to get it back.
            Designs, master data, users and settings are always on.
          </p>
          @for (m of s.module_list; track m.key) {
            <mat-checkbox [checked]="moduleOn(m.key)" (change)="setModule(m.key, $event.checked)">
              {{ m.label }}
            </mat-checkbox>
          }

          <h2>WhatsApp</h2>
          <p class="muted">Order slips and chat bot messages go through your WhatsApp server.</p>
          <mat-form-field appearance="outline">
            <mat-label>WhatsApp server address</mat-label>
            <input
              matInput
              [formControl]="waUrl"
              placeholder="http://103.0.0.1:4000"
              autocomplete="off"
            />
            <mat-hint>The server's address; with or without /v1 at the end</mat-hint>
          </mat-form-field>
          <mat-form-field appearance="outline">
            <mat-label>WhatsApp server API version</mat-label>
            <mat-select [formControl]="waVersion">
              <mat-option value="v1">v1: answers sent or not sent</mat-option>
              <mat-option value="v2">v2: answers the message id</mat-option>
            </mat-select>
            <mat-hint>
              v2 needs the newer WhatsApp server. The chat bot's follow-up when a question is read
              but not answered works only with v2.
            </mat-hint>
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

          <mat-checkbox [formControl]="staffOtp">
            Staff must check every new number with a WhatsApp code
          </mat-checkbox>
          <p class="muted small">
            Off: staff may save a visitor without the code when it cannot be sent; that number is
            marked as not checked. The visitor form always asks for the code. Messages to many
            people go only to numbers checked with a code or known to be on WhatsApp.
          </p>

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
        <h2>Test WhatsApp</h2>
        <p class="muted">
          Sends one short message, or the contact card below, with the saved address and token. Save
          first.
        </p>
        <div class="row wrap">
          <mat-form-field appearance="outline" class="cc">
            <mat-label>Code</mat-label>
            <input matInput [formControl]="testCc" inputmode="numeric" />
          </mat-form-field>
          <mat-form-field appearance="outline">
            <mat-label>Mobile number</mat-label>
            <input matInput [formControl]="testMobile" type="tel" inputmode="tel" />
          </mat-form-field>
          <button matButton="tonal" type="button" (click)="sendTest()" [disabled]="testing()">
            Send a test message
          </button>
          <button matButton type="button" (click)="sendTest(true)" [disabled]="testing()">
            Send a test contact card
          </button>
        </div>
        @if (testResult(); as r) {
          @if (r.sent) {
            <p class="note" role="status">Sent to {{ r.to }}. Check that phone's WhatsApp.</p>
          } @else {
            <div class="error-box" role="alert">Not sent to {{ r.to }}: {{ r.error }}</div>
          }
          @if (r.server) {
            <p class="muted small">
              Called <span class="mono">{{ r.server }}</span>
            </p>
          }
        }

        <p>
          To write one message to many visitors, use
          <a routerLink="/whatsapp/bulk">Message to many visitors</a>.
        </p>

        <h2>WhatsApp log</h2>
        <div class="row">
          <mat-checkbox [formControl]="failedOnly">Failures only</mat-checkbox>
          <span class="spacer"></span>
          <button matButton type="button" (click)="log.reload()">Refresh</button>
        </div>
        @if (log.isLoading()) {
          <mat-progress-bar mode="indeterminate" aria-label="Loading the WhatsApp log" />
        }
        @if (log.value(); as rows) {
          @if (!rows.length) {
            <p class="muted">Nothing sent yet.</p>
          } @else {
            <table class="plain stack" aria-label="WhatsApp log">
              <thead>
                <tr>
                  <th>When</th>
                  <th>What</th>
                  <th>To</th>
                  <th>Result</th>
                </tr>
              </thead>
              <tbody>
                @for (m of rows; track m.id) {
                  <tr>
                    <td data-label="When">{{ m.created_at | date: 'd MMM, h:mm a' }}</td>
                    <td data-label="What">{{ kindLabel(m.kind) }}</td>
                    <td data-label="To" class="mono">
                      +{{ m.to_number }}{{ m.customer_name ? ' (' + m.customer_name + ')' : '' }}
                    </td>
                    <td data-label="Result">
                      @if (m.status === 'sent') {
                        Sent
                      } @else {
                        <span class="fail">Failed: {{ m.error }}</span>
                      }
                    </td>
                  </tr>
                }
              </tbody>
            </table>
          }
        }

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
    .colour {
      display: inline-flex;
      align-items: center;
      gap: 8px;
      min-height: 44px;
      margin-right: 16px;
    }
    .left {
      align-self: flex-start;
    }
    .wrap {
      flex-wrap: wrap;
      align-items: baseline;
    }
    .cc {
      width: 90px;
    }
    .spacer {
      flex: 1;
    }
    .small {
      font-size: 0.85em;
      margin-top: 0;
    }
    .fail {
      color: var(--mat-sys-error);
    }
  `,
})
export class SettingsComponent {
  private readonly http = inject(HttpClient);
  private readonly snack = inject(MatSnackBar);
  protected readonly busy = signal(false);
  /** The brand after a picture was changed; until then the settings have it. */
  protected readonly pictures = signal<Brand | null>(null);
  protected readonly error = signal('');
  protected readonly waUrl = new FormControl('', { nonNullable: true });
  protected readonly waVersion = new FormControl<'v1' | 'v2'>('v1', { nonNullable: true });
  protected readonly waToken = new FormControl('', { nonNullable: true });
  protected readonly baseUrl = new FormControl('', { nonNullable: true });
  protected readonly otp = new FormControl('', { nonNullable: true });
  protected readonly welcome = new FormControl('', { nonNullable: true });
  protected readonly cardName = new FormControl('', { nonNullable: true });
  protected readonly cardNumbers = new FormControl('', { nonNullable: true });
  protected readonly interval = new FormControl(20, { nonNullable: true });
  protected readonly staffOtp = new FormControl(false, { nonNullable: true });
  protected readonly firmName = new FormControl('', { nonNullable: true });
  protected readonly firmShort = new FormControl('', { nonNullable: true });
  protected readonly brandColor = new FormControl('', { nonNullable: true });
  protected readonly brandText = new FormControl('', { nonNullable: true });
  protected readonly orderPrefix = new FormControl('', { nonNullable: true });
  protected readonly exOrderPrefix = new FormControl('', { nonNullable: true });
  private readonly brand = inject(BrandService);
  /** The module switches as ticked, saved with the rest. */
  protected readonly modules = signal<Record<string, boolean>>({});
  private readonly appInfo = inject(AppInfoService);
  private readonly api = inject(ExhibitionsApi);
  protected readonly testCc = new FormControl('91', { nonNullable: true });
  protected readonly testMobile = new FormControl('', { nonNullable: true });
  protected readonly testing = signal(false);
  protected readonly testResult = signal<WhatsAppTestResult | null>(null);
  protected readonly failedOnly = new FormControl(false, { nonNullable: true });
  private readonly failedOnlyValue = toSignal(this.failedOnly.valueChanges, {
    initialValue: false,
  });
  protected readonly log = rxResource({
    params: () => ({ failed: this.failedOnlyValue() }),
    stream: ({ params }) => this.api.whatsappLog(params.failed),
  });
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
    this.waVersion.setValue(s.whatsapp_api_version || 'v1');
    this.baseUrl.setValue(s.public_base_url);
    this.waToken.setValue('');
    this.otp.setValue(s.otp_template);
    this.welcome.setValue(s.welcome_template);
    this.cardName.setValue(s.contact_name);
    this.cardNumbers.setValue(s.contact_numbers);
    this.interval.setValue(s.send_interval_seconds);
    this.staffOtp.setValue(s.staff_otp_required);
    this.firmName.setValue(s.firm_name ?? '');
    this.firmShort.setValue(s.firm_short_name ?? '');
    this.modules.set({ ...(s.modules ?? {}) });
    this.brandColor.setValue(s.brand.color);
    this.brandText.setValue(s.brand.text_color);
    this.orderPrefix.setValue(s.order_prefix);
    this.exOrderPrefix.setValue(s.exhibition_order_prefix);
  }

  protected sample(prefix: string): string {
    return prefix.trim().toUpperCase() + '0001';
  }

  /** Only the pictures come from the answer: what is typed in the form and not saved yet stays. */
  protected pictureChanged(b: Brand): void {
    this.brand.set(b);
    this.pictures.set(b);
    this.snack.open('Picture saved', 'OK', { duration: 3000 });
  }

  protected moduleOn(key: string): boolean {
    return this.modules()[key] !== false;
  }

  protected setModule(key: string, on: boolean): void {
    this.modules.update((m) => ({ ...m, [key]: on }));
  }

  private put(body: Record<string, unknown>): void {
    this.busy.set(true);
    this.error.set('');
    this.http.put<PortalSettings>('/api/v1/settings', body).subscribe({
      next: (s) => {
        this.fill(s);
        this.settings.set(s);
        this.busy.set(false);
        this.appInfo.reload();
        this.brand.set(s.brand);
        this.pictures.set(null);
        this.snack.open('Settings saved', 'OK', { duration: 3000 });
      },
      error: async (e) => {
        this.error.set((await toApiError(e)).message);
        this.busy.set(false);
      },
    });
  }

  save(): void {
    const body: Record<string, unknown> = {
      firm_name: this.firmName.value.trim(),
      firm_short_name: this.firmShort.value.trim(),
      modules: this.modules(),
      brand_color: this.brandColor.value,
      brand_text_color: this.brandText.value,
      order_prefix: this.orderPrefix.value.trim(),
      exhibition_order_prefix: this.exOrderPrefix.value.trim(),
      whatsapp_api_url: this.waUrl.value.trim(),
      whatsapp_api_version: this.waVersion.value,
      public_base_url: this.baseUrl.value.trim(),
      otp_template: this.otp.value,
      welcome_template: this.welcome.value,
      contact_name: this.cardName.value,
      contact_numbers: this.cardNumbers.value,
      send_interval_seconds: Number(this.interval.value) || 0,
      staff_otp_required: this.staffOtp.value,
    };
    if (this.waToken.value.trim()) body['whatsapp_api_token'] = this.waToken.value.trim();
    this.put(body);
  }

  kindLabel(kind: string): string {
    return KIND_LABELS[kind] ?? kind;
  }

  sendTest(card = false): void {
    const mobile = this.testMobile.value.trim();
    if (!mobile) {
      this.error.set('Type a mobile number for the test message');
      return;
    }
    this.testing.set(true);
    this.testResult.set(null);
    this.api.whatsappTest(this.testCc.value.trim(), mobile, card).subscribe({
      next: (r) => {
        this.testResult.set(r);
        this.testing.set(false);
        this.log.reload();
      },
      error: async (e) => {
        this.testResult.set({
          to: mobile,
          sent: false,
          error: (await toApiError(e)).message,
          server: '',
        });
        this.testing.set(false);
      },
    });
  }

  clearToken(): void {
    this.put({ whatsapp_api_token: '' });
  }
}
