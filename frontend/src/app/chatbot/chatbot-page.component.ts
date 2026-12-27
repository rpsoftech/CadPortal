import { DatePipe } from '@angular/common';
import { Component, effect, inject, signal } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MatCheckboxModule } from '@angular/material/checkbox';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatProgressBarModule } from '@angular/material/progress-bar';
import { MatSnackBar } from '@angular/material/snack-bar';
import { MatTabsModule } from '@angular/material/tabs';
import { Router, RouterLink } from '@angular/router';
import { HttpErrorResponse } from '@angular/common/http';
import { BotSettings, ChatbotApi } from './chatbot-api';

function message(e: unknown): string {
  if (e instanceof HttpErrorResponse) return e.error?.error ?? e.message;
  return String(e);
}

/**
 * The chat bot module's home: its flows, the chats waiting for a person, and its settings (webhook
 * secret, auto-reply, allowed API hosts and their secrets, staff numbers told on a hand-off).
 */
@Component({
  selector: 'app-chatbot-page',
  imports: [
    DatePipe,
    FormsModule,
    RouterLink,
    MatButtonModule,
    MatCheckboxModule,
    MatFormFieldModule,
    MatInputModule,
    MatProgressBarModule,
    MatTabsModule,
  ],
  template: `
    <div class="page">
      <h1>WhatsApp chat bot</h1>
      <mat-tab-group>
        <mat-tab label="Flows">
          <div class="tab">
            <div class="row">
              <button matButton="filled" type="button" (click)="newFlow()">New flow</button>
            </div>
            @if (flows.isLoading()) {
              <mat-progress-bar mode="indeterminate" aria-label="Loading flows" />
            }
            @if (flows.value(); as list) {
              @if (!list.length) {
                <p class="muted">
                  No flows yet. An exhibition's WhatsApp messages tab can make its chat flow.
                </p>
              } @else {
                <table class="plain stack" aria-label="Flows">
                  <thead>
                    <tr>
                      <th>Flow</th>
                      <th>Code</th>
                      <th>Days</th>
                      <th>On</th>
                    </tr>
                  </thead>
                  <tbody>
                    @for (f of list; track f.id) {
                      <tr>
                        <td data-label="Flow">
                          <a [routerLink]="['/chatbot/flows', f.id]">{{ f.name }}</a>
                        </td>
                        <td data-label="Code" class="mono">{{ f.trigger_code || '—' }}</td>
                        <td data-label="Days">
                          {{ f.starts_on ? f.starts_on + ' to ' + f.ends_on : 'Always' }}
                          {{ f.extra_days ? '+' + f.extra_days : '' }}
                        </td>
                        <td data-label="On">{{ f.on ? 'On' : 'Off' }}</td>
                      </tr>
                    }
                  </tbody>
                </table>
              }
            }
          </div>
        </mat-tab>
        <mat-tab label="Waiting for a person">
          <div class="tab">
            <p class="muted">
              Chats handed to staff, by a step, a keyword, wrong answers, or someone typing from the
              stall number. The bot stays quiet in them until you hand them back.
            </p>
            <div class="row">
              <button matButton type="button" (click)="waiting.reload()">Refresh</button>
            </div>
            @if (waiting.value(); as list) {
              @if (!list.length) {
                <p class="muted">None waiting.</p>
              }
              @for (c of list; track c.id) {
                <div class="row wrap item">
                  <span class="mono">+{{ c.number }}</span>
                  <span class="muted"
                    >at {{ c.node_id || 'start' }}, {{ c.updated_at | date: 'd MMM, h:mm a' }}</span
                  >
                  <span class="spacer"></span>
                  <button matButton type="button" (click)="handBack(c.id)">
                    Hand back to the bot
                  </button>
                </div>
              }
            }
          </div>
        </mat-tab>
        <mat-tab label="Settings">
          @if (st(); as s) {
            <form class="tab col" (submit)="$event.preventDefault(); save()">
              <h2>Webhooks</h2>
              <p class="muted small">
                Your WhatsApp server sends messages to
                <span class="mono">{{ base }}/api/v1/public/whatsapp/incoming</span>, the ones the
                stall number sends to <span class="mono">…/outgoing</span>, and message statuses to
                <span class="mono">…/status</span>, each with this secret in the
                <span class="mono">X-Webhook-Secret</span> header. No secret: the bot is off.
              </p>
              <mat-form-field appearance="outline">
                <mat-label>Webhook secret</mat-label>
                <input
                  matInput
                  [type]="secretShown() ? 'text' : 'password'"
                  [(ngModel)]="secret"
                  name="secret"
                  autocomplete="new-password"
                />
                <mat-hint>
                  {{
                    s.secret_set
                      ? 'A secret is saved (ends ' +
                        s.secret_last4 +
                        '). Type a new one to replace it.'
                      : '16 to 200 characters.'
                  }}
                </mat-hint>
              </mat-form-field>
              <div class="row">
                <button matButton type="button" (click)="makeSecret()">Make a new secret</button>
              </div>
              @if (secretShown()) {
                <p class="note" role="status">
                  Copy this secret to your WhatsApp server now, then save. It is not shown again.
                </p>
              }

              <h2>Auto-reply</h2>
              <p class="muted small">
                For a message outside any flow that nobody answers from the stall number within the
                wait. Once a day per number at most; never after STOP; never to groups.
              </p>
              <mat-checkbox [(ngModel)]="autoOn" name="autoOn">Send the auto-reply</mat-checkbox>
              <mat-form-field appearance="outline">
                <mat-label>Wait (seconds)</mat-label>
                <input
                  matInput
                  type="number"
                  min="10"
                  max="86400"
                  [(ngModel)]="autoWait"
                  name="autoWait"
                />
                <mat-hint>10 seconds to 24 hours; 300 is 5 minutes.</mat-hint>
              </mat-form-field>
              <mat-form-field appearance="outline">
                <mat-label>Auto-reply</mat-label>
                <textarea
                  matInput
                  rows="2"
                  [(ngModel)]="autoText"
                  name="autoText"
                  [placeholder]="s.built_in_auto_reply"
                ></textarea>
              </mat-form-field>

              <h2>Hand-off to a person</h2>
              <mat-form-field appearance="outline">
                <mat-label>Staff numbers to tell</mat-label>
                <input
                  matInput
                  [(ngModel)]="staffNumbers"
                  name="staffNumbers"
                  placeholder="919876543210, 919876543211"
                />
                <mat-hint>Up to 5, with the country code. They get a WhatsApp message.</mat-hint>
              </mat-form-field>
              <mat-form-field appearance="outline">
                <mat-label>What they are told</mat-label>
                <textarea
                  matInput
                  rows="2"
                  [(ngModel)]="alert"
                  name="alert"
                  [placeholder]="s.built_in_handoff_alert"
                ></textarea>
                <mat-hint
                  >{{ '{' }}number{{ '}' }}, {{ '{' }}name{{ '}' }} and {{ '{' }}reason{{ '}' }} are
                  filled in.</mat-hint
                >
              </mat-form-field>

              <h2>Web APIs a flow may call</h2>
              <mat-form-field appearance="outline">
                <mat-label>Allowed hosts</mat-label>
                <input
                  matInput
                  [(ngModel)]="hosts"
                  name="hosts"
                  placeholder="api.example.com, cadportal.example.in"
                />
                <mat-hint>An API step calls only these hosts.</mat-hint>
              </mat-form-field>
              @if (error()) {
                <div class="error-box" role="alert">{{ error() }}</div>
              }
              <div class="row">
                <button matButton="filled" type="submit" [disabled]="busy()">Save settings</button>
              </div>

              <h3>Secrets for API steps</h3>
              <p class="muted small">
                Kept sealed and never shown again; a step names one to send it in a header. Saved:
                {{ s.secrets.length ? s.secrets.join(', ') : 'none' }}.
              </p>
              <div class="row wrap">
                <mat-form-field appearance="outline">
                  <mat-label>Name</mat-label>
                  <input matInput [(ngModel)]="secretName" name="secretName" />
                </mat-form-field>
                <mat-form-field appearance="outline">
                  <mat-label>Value</mat-label>
                  <input
                    matInput
                    type="password"
                    [(ngModel)]="secretValue"
                    name="secretValue"
                    autocomplete="new-password"
                  />
                </mat-form-field>
                <button matButton type="button" (click)="saveApiSecret()">Save the secret</button>
              </div>
            </form>
          }
        </mat-tab>
      </mat-tab-group>
    </div>
  `,
  styles: `
    .tab {
      padding: 16px 0;
    }
    .col {
      display: flex;
      flex-direction: column;
      gap: 8px;
      max-width: 640px;
    }
    .wrap {
      flex-wrap: wrap;
      gap: 8px;
      align-items: baseline;
    }
    .item {
      border-bottom: 1px solid var(--mat-sys-outline-variant);
      padding: 6px 0;
    }
    .spacer {
      flex: 1;
    }
    .small {
      font-size: 0.85em;
    }
  `,
})
export class ChatbotPageComponent {
  private readonly api = inject(ChatbotApi);
  private readonly snack = inject(MatSnackBar);
  private readonly router = inject(Router);
  protected readonly base = location.origin;
  protected readonly flows = rxResource({ stream: () => this.api.flows() });
  protected readonly waiting = rxResource({ stream: () => this.api.conversations(0, 'paused') });
  private readonly settings = rxResource({ stream: () => this.api.settings() });
  protected readonly st = signal<BotSettings | null>(null);
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  protected readonly secretShown = signal(false);
  protected secret = '';
  protected autoOn = false;
  protected autoWait = 300;
  protected autoText = '';
  protected staffNumbers = '';
  protected alert = '';
  protected hosts = '';
  protected secretName = '';
  protected secretValue = '';

  constructor() {
    effect(() => {
      const s = this.settings.value();
      if (s) this.fill(s);
    });
  }

  private fill(s: BotSettings): void {
    this.st.set(s);
    this.secret = '';
    this.secretShown.set(false);
    this.autoOn = s.auto_reply_on;
    this.autoWait = s.auto_reply_wait_seconds;
    this.autoText = s.auto_reply_text;
    this.staffNumbers = s.handoff_numbers.join(', ');
    this.alert = s.handoff_alert;
    this.hosts = s.api_hosts.join(', ');
  }

  private list(v: string): string[] {
    return v
      .split(/[\s,]+/)
      .map((x) => x.trim())
      .filter(Boolean);
  }

  protected save(): void {
    this.busy.set(true);
    this.error.set('');
    this.api
      .saveSettings({
        ...(this.secret.trim() ? { secret: this.secret.trim() } : {}),
        auto_reply_on: this.autoOn,
        auto_reply_wait_seconds: Number(this.autoWait) || 0,
        auto_reply_text: this.autoText,
        handoff_numbers: this.list(this.staffNumbers),
        handoff_alert: this.alert,
        api_hosts: this.list(this.hosts),
      })
      .subscribe({
        next: (s) => {
          this.fill(s);
          this.busy.set(false);
          this.snack.open('Settings saved', 'OK', { duration: 3000 });
        },
        error: (e) => {
          this.error.set(message(e));
          this.busy.set(false);
        },
      });
  }

  protected makeSecret(): void {
    const bytes = new Uint8Array(24);
    crypto.getRandomValues(bytes);
    this.secret = btoa(String.fromCharCode(...bytes))
      .replace(/\+/g, '-')
      .replace(/\//g, '_');
    this.secretShown.set(true);
  }

  protected saveApiSecret(): void {
    this.error.set('');
    this.api.saveSecret(this.secretName.trim(), this.secretValue).subscribe({
      next: (s) => {
        this.st.set(s);
        this.secretValue = '';
        this.snack.open('Secret saved', 'OK', { duration: 3000 });
      },
      error: (e) => this.error.set(message(e)),
    });
  }

  protected handBack(id: number): void {
    this.api.handBack(id).subscribe({
      next: () => {
        this.waiting.reload();
        this.snack.open('Handed back to the bot', 'OK', { duration: 3000 });
      },
      error: (e) => this.snack.open(message(e), 'OK', { duration: 5000 }),
    });
  }

  protected newFlow(): void {
    this.api
      .createFlow({
        key: '',
        name: 'New flow',
        on: false,
        trigger_code: '',
        trigger_pattern: '',
        starts_on: '',
        ends_on: '',
        extra_days: 0,
        tz: 'Asia/Kolkata',
        graph: {
          start: 'hello',
          nodes: [
            { id: 'hello', type: 'message', text: 'Hello!', x: 40, y: 40 },
            { id: 'end', type: 'end', x: 40, y: 160 },
          ],
          edges: [{ from: 'hello', to: 'end' }],
          settings: {},
        },
      })
      .subscribe({
        next: (f) => this.router.navigate(['/chatbot/flows', f.id]),
        error: (e) => this.snack.open(message(e), 'OK', { duration: 5000 }),
      });
  }
}
