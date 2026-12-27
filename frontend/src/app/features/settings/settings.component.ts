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
import { MatSnackBar } from '@angular/material/snack-bar';
import { RouterLink } from '@angular/router';
import { toApiError } from '../../core/errors';
import { ChatWording, ExhibitionsApi, WhatsAppTestResult } from '../../core/exhibitions-api';
import { ChatQuestionsEditorComponent } from '../../shared/chat-questions-editor.component';

const KIND_LABELS: Record<string, string> = {
  otp: 'Code',
  greeting: 'Welcome',
  contact_card: 'Contact card',
  order: 'Order slip',
  liked_designs: 'Liked designs',
  top_designs: 'Top designs',
  bulk: 'Message to many',
  chat: 'Chat question',
  auto_reply: 'Auto-reply',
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
  whatsapp_token_set: boolean;
  whatsapp_token_last4: string;
  public_base_url: string;
  env_whatsapp: boolean;
  env_public_base_url: string;
  inbound_secret_set: boolean;
  inbound_secret_last4: string;
  chat: ChatWording;
  built_in_chat: ChatWording;
  auto_reply_on: boolean;
  auto_reply_wait_seconds: number;
  auto_reply_template: string;
  built_in_auto_reply: string;
}

/**
 * Admin settings that change without a server restart: the WhatsApp HTTP API 2 server and token, the
 * secret for incoming messages, the default chat questions, the auto-reply, and the portal's public
 * address for visitor QR links. The token is stored encrypted and never shown again.
 * Each exhibition keeps its own name, dates, visitor form and group link on its own page.
 */
@Component({
  selector: 'app-settings',
  imports: [
    DatePipe,
    ReactiveFormsModule,
    RouterLink,
    MatButtonModule,
    MatCheckboxModule,
    MatFormFieldModule,
    MatInputModule,
    MatProgressBarModule,
    ChatQuestionsEditorComponent,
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
              placeholder="http://103.0.0.1:4000"
              autocomplete="off"
            />
            <mat-hint>The server's address; with or without /v1 at the end</mat-hint>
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

          <h2>Incoming WhatsApp messages</h2>
          <p class="muted">
            Your WhatsApp server sends each message to and from the stall number to
            <span class="mono">{{ inboundUrl(s) }}</span> with this secret in the
            <span class="mono">X-Webhook-Secret</span> header. No secret: incoming messages are off.
          </p>
          <mat-form-field appearance="outline">
            <mat-label>Secret for incoming messages</mat-label>
            <input
              matInput
              [type]="secretShown() ? 'text' : 'password'"
              [formControl]="inboundSecret"
              autocomplete="new-password"
            />
            <mat-hint>
              @if (s.inbound_secret_set) {
                A secret is saved (ends {{ s.inbound_secret_last4 }}). Type a new one to replace it.
              } @else {
                16 to 200 characters. Give the same secret to your WhatsApp server.
              }
            </mat-hint>
          </mat-form-field>
          <div class="row wrap">
            <button matButton type="button" (click)="newSecret()">Make a new secret</button>
            @if (s.inbound_secret_set) {
              <button matButton type="button" (click)="clearSecret()">
                Remove the secret (turns incoming messages off)
              </button>
            }
          </div>
          @if (secretShown()) {
            <p class="note" role="status">
              Copy this secret to your WhatsApp server now, then save. It is not shown again.
            </p>
          }

          <h3>Default chat questions</h3>
          <p class="muted small">
            Asked after the welcome when a visitor sends the chat QR's message, only for details the
            portal is missing. An exhibition can have its own list on its WhatsApp messages tab.
          </p>
          <app-chat-questions-editor
            [value]="chat()"
            [fallback]="s.built_in_chat"
            (changed)="chat.set($event)"
          />

          <h3>Auto-reply</h3>
          <p class="muted small">
            For any other message to the stall number, outside an exhibition's chat. If nobody
            answers it from the stall number within the wait, this goes once. At most one a day to
            the same number; never to a number that replied STOP, and never to groups.
          </p>
          <mat-checkbox [formControl]="autoOn">Send the auto-reply</mat-checkbox>
          <mat-form-field appearance="outline">
            <mat-label>Wait before the auto-reply (seconds)</mat-label>
            <input matInput type="number" min="10" max="86400" [formControl]="autoWait" />
            <mat-hint
              >{{ waitText(autoWait.value) }}. 10 seconds to 24 hours; default 5 minutes.</mat-hint
            >
          </mat-form-field>
          <mat-form-field appearance="outline">
            <mat-label>Auto-reply</mat-label>
            <textarea
              matInput
              rows="3"
              [formControl]="autoText"
              [placeholder]="s.built_in_auto_reply"
            ></textarea>
            <mat-hint
              >Empty uses the wording shown in the box. {{ '{' }}customer_name{{
                '}'
              }}
              works.</mat-hint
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
  protected readonly error = signal('');
  protected readonly waUrl = new FormControl('', { nonNullable: true });
  protected readonly waToken = new FormControl('', { nonNullable: true });
  protected readonly baseUrl = new FormControl('', { nonNullable: true });
  protected readonly otp = new FormControl('', { nonNullable: true });
  protected readonly welcome = new FormControl('', { nonNullable: true });
  protected readonly cardName = new FormControl('', { nonNullable: true });
  protected readonly cardNumbers = new FormControl('', { nonNullable: true });
  protected readonly interval = new FormControl(20, { nonNullable: true });
  protected readonly staffOtp = new FormControl(false, { nonNullable: true });
  protected readonly inboundSecret = new FormControl('', { nonNullable: true });
  protected readonly secretShown = signal(false);
  protected readonly chat = signal<ChatWording>({ questions: [], done: '' });
  protected readonly autoOn = new FormControl(false, { nonNullable: true });
  protected readonly autoWait = new FormControl(300, { nonNullable: true });
  protected readonly autoText = new FormControl('', { nonNullable: true });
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
    this.baseUrl.setValue(s.public_base_url);
    this.waToken.setValue('');
    this.otp.setValue(s.otp_template);
    this.welcome.setValue(s.welcome_template);
    this.cardName.setValue(s.contact_name);
    this.cardNumbers.setValue(s.contact_numbers);
    this.interval.setValue(s.send_interval_seconds);
    this.staffOtp.setValue(s.staff_otp_required);
    this.inboundSecret.setValue('');
    this.secretShown.set(false);
    this.chat.set({ questions: s.chat?.questions ?? [], done: s.chat?.done ?? '' });
    this.autoOn.setValue(s.auto_reply_on);
    this.autoWait.setValue(s.auto_reply_wait_seconds);
    this.autoText.setValue(s.auto_reply_template);
  }

  private put(body: Record<string, unknown>): void {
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
    const body: Record<string, unknown> = {
      whatsapp_api_url: this.waUrl.value.trim(),
      public_base_url: this.baseUrl.value.trim(),
      otp_template: this.otp.value,
      welcome_template: this.welcome.value,
      contact_name: this.cardName.value,
      contact_numbers: this.cardNumbers.value,
      send_interval_seconds: Number(this.interval.value) || 0,
      staff_otp_required: this.staffOtp.value,
      chat: this.chat(),
      auto_reply_on: this.autoOn.value,
      auto_reply_wait_seconds: Number(this.autoWait.value) || 0,
      auto_reply_template: this.autoText.value,
    };
    if (this.waToken.value.trim()) body['whatsapp_api_token'] = this.waToken.value.trim();
    if (this.inboundSecret.value.trim()) body['inbound_secret'] = this.inboundSecret.value.trim();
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

  protected inboundUrl(s: PortalSettings): string {
    const base = (s.public_base_url || s.env_public_base_url || location.origin).replace(
      /\/+$/,
      '',
    );
    return base + '/api/v1/public/whatsapp/inbound';
  }

  protected waitText(seconds: number): string {
    const n = Number(seconds) || 0;
    if (n < 60) return `${n} seconds`;
    const m = Math.floor(n / 60);
    const r = n % 60;
    return r ? `${m} min ${r} s` : `${m} minute${m === 1 ? '' : 's'}`;
  }

  /** A random 32-character secret, shown once so it can be copied to the WhatsApp server. */
  protected newSecret(): void {
    const bytes = new Uint8Array(24);
    crypto.getRandomValues(bytes);
    const b64 = btoa(String.fromCharCode(...bytes))
      .replace(/\+/g, '-')
      .replace(/\//g, '_');
    this.inboundSecret.setValue(b64);
    this.secretShown.set(true);
  }

  clearSecret(): void {
    this.put({ inbound_secret: '' });
  }

  clearToken(): void {
    this.put({ whatsapp_api_token: '' });
  }
}
