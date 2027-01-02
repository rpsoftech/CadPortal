import { DatePipe } from '@angular/common';
import { HttpErrorResponse } from '@angular/common/http';
import { Component, computed, inject, input, signal } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { MatButtonModule } from '@angular/material/button';
import { MatCheckboxModule } from '@angular/material/checkbox';
import { MatSnackBar } from '@angular/material/snack-bar';
import { of } from 'rxjs';
import { ChatbotApi, Conversation } from './chatbot-api';
import { STATUS_LABELS, deliveryLabel, gone, whileInFront } from './live';

/**
 * The chats of one flow, or of every flow, as they happen: the list and the messages of the picked one,
 * looked at again every few seconds while the page is in front. A chat staff have can be handed back.
 */
@Component({
  selector: 'app-bot-chats',
  imports: [DatePipe, MatButtonModule, MatCheckboxModule],
  template: `
    <mat-checkbox [checked]="waitingOnly()" (change)="waitingOnly.set($event.checked)">
      Only chats waiting for a person
    </mat-checkbox>
    @if (chats.error() || chat.error()) {
      <p class="error-box" role="alert">
        The chats could not be loaded.
        {{ lost() ? 'Open this page again to retry.' : 'Trying again.' }}
      </p>
    }
    @if (hidden.error()) {
      <p class="error-box" role="alert">
        Messages from people whose number WhatsApp hides could not be loaded. Look at the stall
        phone.
      </p>
    }
    @if (hiddenList().length) {
      <section class="note" aria-label="Written without a phone number">
        <strong>Answer these from the stall phone.</strong> WhatsApp hides their number, so the bot
        cannot.
        <ul>
          @for (h of hiddenList(); track h.lid) {
            <li>
              {{ h.name || 'No name' }}, {{ h.at | date: 'd MMM, h:mm a' }}:
              {{ h.text || '(picture or voice note)' }}
            </li>
          }
        </ul>
      </section>
    }
    <div class="split">
      @if (list(); as all) {
        <ul class="list" aria-label="Chats">
          @for (c of all; track c.id) {
            <li>
              <button
                type="button"
                class="chat"
                [attr.aria-pressed]="picked() === c.id"
                (click)="picked.set(c.id)"
              >
                <span class="top">
                  <strong>{{ c.name || '+' + c.number }}</strong>
                  <span class="muted small">{{ c.updated_at | date: 'd MMM, h:mm a' }}</span>
                </span>
                <span class="small last">{{ c.last_text || '(picture or voice note)' }}</span>
                <span class="muted small"
                  >{{ status[c.status] }}{{ c.test ? ' (test)' : ''
                  }}{{ flowId() ? '' : ', ' + c.flow_name }}</span
                >
              </button>
            </li>
          } @empty {
            <li class="muted">{{ waitingOnly() ? 'None waiting.' : 'No chats yet.' }}</li>
          }
        </ul>
      }
      @if (open(); as c) {
        <section class="open" aria-label="Messages">
          <div class="row">
            <span class="mono">+{{ c.number }}</span>
            <span class="muted"
              >{{ status[c.status] }}{{ c.node_id ? ', at step ' + c.node_id : '' }}</span
            >
            @if (c.status === 'paused') {
              <button matButton type="button" (click)="handBack(c)" [disabled]="busy()">
                Hand back to the bot
              </button>
            }
          </div>
          <ol class="lines" tabindex="0" aria-label="Chat, oldest first">
            @for (l of c.lines; track $index) {
              <li [class]="l.from">
                <span class="small who">{{ who[l.from] }}</span>
                <span class="text">{{ l.text || '(picture or voice note)' }}</span>
                <span class="small" [class.failed]="l.delivery === 'failed'">
                  {{ l.at | date: 'd MMM, h:mm a' }}
                  {{ delivery(l) }}
                </span>
              </li>
            }
          </ol>
        </section>
      }
    </div>
  `,
  styles: `
    .note {
      padding: 8px 12px;
      margin: 8px 0;
      border: 1px solid var(--mat-sys-outline);
      border-radius: 8px;
      overflow-wrap: anywhere;
    }
    .split {
      display: grid;
      grid-template-columns: minmax(0, 1fr) minmax(0, 1.5fr);
      gap: 16px;
      align-items: start;
    }
    .list,
    .lines {
      list-style: none;
      margin: 0;
      padding: 0;
      max-height: 65vh;
      overflow: auto;
    }
    .chat {
      display: flex;
      flex-direction: column;
      gap: 2px;
      width: 100%;
      min-height: 44px;
      padding: 8px 12px;
      text-align: left;
      font: inherit;
      color: inherit;
      background: none;
      border: 0;
      border-bottom: 1px solid var(--mat-sys-outline-variant);
      cursor: pointer;
    }
    .chat[aria-pressed='true'] {
      background: var(--mat-sys-surface-container-high);
    }
    .chat:focus-visible,
    .lines:focus-visible {
      outline: 2px solid var(--mat-sys-primary);
      outline-offset: -2px;
    }
    .top {
      display: flex;
      flex-wrap: wrap;
      justify-content: space-between;
      gap: 0 8px;
    }
    .last {
      overflow: hidden;
      white-space: nowrap;
      text-overflow: ellipsis;
    }
    .small {
      font-size: 0.85em;
    }
    .lines {
      display: flex;
      flex-direction: column;
      gap: 8px;
      padding: 8px 4px;
    }
    .lines li {
      display: flex;
      flex-direction: column;
      max-width: 85%;
      padding: 8px 12px;
      border-radius: 12px;
      background: var(--mat-sys-surface-container);
      color: var(--mat-sys-on-surface);
    }
    .lines li.bot,
    .lines li.staff {
      align-self: flex-end;
    }
    .lines li.bot {
      background: var(--mat-sys-surface-container-highest);
    }
    .lines li.staff {
      border: 1px solid var(--mat-sys-outline);
    }
    .lines li.visitor {
      align-self: flex-start;
    }
    .text {
      white-space: pre-wrap;
      overflow-wrap: anywhere;
    }
    .failed {
      color: var(--mat-sys-error);
    }
    @media (max-width: 700px) {
      .split {
        grid-template-columns: minmax(0, 1fr);
      }
      .list {
        max-height: 40vh;
      }
    }
  `,
})
export class BotChatsComponent {
  private readonly api = inject(ChatbotApi);
  private readonly snack = inject(MatSnackBar);
  /** 0: the chats of every flow. */
  readonly flowId = input(0);
  protected readonly status = STATUS_LABELS;
  protected readonly delivery = deliveryLabel;
  protected readonly who = { visitor: 'Visitor', bot: 'Bot', staff: 'Staff, from the phone' };
  protected readonly waitingOnly = signal(false);
  protected readonly picked = signal(0);
  protected readonly busy = signal(false);
  protected readonly chats = rxResource({
    params: () => ({ flow: this.flowId(), status: this.waitingOnly() ? 'paused' : '' }),
    stream: ({ params }) => this.api.conversations(params.flow, params.status),
  });
  protected readonly chat = rxResource({
    params: () => this.picked(),
    stream: ({ params }) => (params ? this.api.conversation(params) : of(null)),
  });
  protected readonly hidden = rxResource({
    params: () => this.flowId(),
    stream: ({ params }) => (params ? of([]) : this.api.hiddenSenders()),
  });
  protected readonly lost = computed(() => gone(this.chats.error()) || gone(this.chat.error()));
  protected readonly hiddenList = computed(() =>
    this.hidden.hasValue() ? this.hidden.value() : [],
  );
  protected readonly list = computed(() => (this.chats.hasValue() ? this.chats.value() : null));
  protected readonly open = computed(() => (this.chat.hasValue() ? this.chat.value() : null));

  constructor() {
    whileInFront(() => this.refresh());
  }

  private refresh(): void {
    if (!gone(this.chats.error())) this.chats.reload();
    if (!this.flowId() && !gone(this.hidden.error())) this.hidden.reload();
    if (this.picked() && !gone(this.chat.error())) this.chat.reload();
  }

  protected handBack(c: Conversation): void {
    if (this.busy()) return;
    this.busy.set(true);
    this.api.handBack(c.id).subscribe({
      next: () => {
        this.busy.set(false);
        this.refresh();
        this.snack.open('Handed back to the bot', 'OK', { duration: 3000 });
      },
      error: (e: unknown) => {
        this.busy.set(false);
        this.snack.open(
          (e instanceof HttpErrorResponse && e.error?.error) || 'Could not hand it back',
          'OK',
          { duration: 5000 },
        );
      },
    });
  }
}
