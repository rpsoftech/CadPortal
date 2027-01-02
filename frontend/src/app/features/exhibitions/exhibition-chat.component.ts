import { Component, computed, inject, input, signal } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { MatButtonModule } from '@angular/material/button';
import { MatSnackBar } from '@angular/material/snack-bar';
import { RouterLink } from '@angular/router';
import { toApiError } from '../../core/errors';
import { ExhibitionsApi } from '../../core/exhibitions-api';

/**
 * An exhibition's WhatsApp chat: the code and first message its chat QR carries, a link to copy, and
 * (for admins) the chat bot flow that answers it.
 */
@Component({
  selector: 'app-exhibition-chat',
  imports: [MatButtonModule, RouterLink],
  template: `
    <h3>WhatsApp chat</h3>
    @if (chat.error()) {
      <p class="error-box" role="alert">
        The WhatsApp chat could not be loaded.
        <button matButton type="button" (click)="chat.reload()">Try again</button>
      </p>
    }
    @if (info(); as c) {
      <p class="muted small">
        A visitor who sends <span class="mono">{{ c.code }}</span> to your number starts this
        exhibition's chat. The link below opens WhatsApp with it typed in.
      </p>
      <pre class="preview" aria-label="First message">{{ c.hello }}</pre>
      @if (link(); as l) {
        <div class="row wrap">
          <span class="mono small link">{{ l }}</span>
          <button matButton type="button" (click)="copy(l)">Copy the link</button>
        </div>
      } @else {
        <p class="muted small">Add a contact card number above to get the chat link.</p>
      }
      @if (!c.bot_on) {
        <p class="muted small">
          The chat bot is turned off in Settings, or not set up on this server.
        </p>
      } @else if (canEdit()) {
        <div class="row wrap">
          @if (c.flow_id) {
            <span>Chat flow: {{ c.on ? 'on' : 'off' }}</span>
            <a matButton [routerLink]="['/chatbot/flows', c.flow_id]">Open the chat flow</a>
          } @else {
            <button matButton type="button" (click)="make()" [disabled]="busy()">
              Make the chat flow
            </button>
            <span class="muted small">It starts switched off.</span>
          }
        </div>
      }
    }
  `,
  styles: `
    .wrap {
      flex-wrap: wrap;
      align-items: center;
      gap: 8px;
    }
    .small {
      font-size: 0.85em;
    }
    .link {
      word-break: break-all;
    }
    .preview {
      white-space: pre-wrap;
      font: inherit;
      padding: 8px 12px;
      border-radius: 8px;
      background: var(--mat-sys-surface-container);
      margin: 0 0 8px;
    }
  `,
})
export class ExhibitionChatComponent {
  private readonly api = inject(ExhibitionsApi);
  private readonly snack = inject(MatSnackBar);
  readonly exhibitionId = input.required<number>();
  /** The exhibition's contact card numbers; the first one is the number the chat goes to. */
  readonly numbers = input('');
  readonly canEdit = input(false);
  protected readonly busy = signal(false);
  protected readonly chat = rxResource({
    params: () => this.exhibitionId(),
    stream: ({ params }) => this.api.exhibitionChat(params),
  });
  /** The chat once loaded; reading a resource that failed throws. */
  protected readonly info = computed(() => (this.chat.hasValue() ? this.chat.value() : null));
  protected readonly link = computed(() => chatLink(this.numbers(), this.info()?.hello ?? ''));

  protected copy(l: string): void {
    navigator.clipboard.writeText(l).then(
      () => this.snack.open('Link copied', 'OK', { duration: 2000 }),
      () => this.snack.open('Could not copy; select the link instead', 'OK', { duration: 4000 }),
    );
  }

  protected make(): void {
    this.busy.set(true);
    this.api.makeExhibitionChat(this.exhibitionId()).subscribe({
      next: (c) => {
        this.chat.set(c);
        this.busy.set(false);
        this.snack.open('Chat flow made, switched off', 'OK', { duration: 3000 });
      },
      error: async (e) => {
        this.busy.set(false);
        this.snack.open((await toApiError(e)).message, 'OK', { duration: 5000 });
      },
    });
  }
}

/** A wa.me link to the first of the numbers, with the hello typed in; '' without a number. */
export function chatLink(numbers: string, hello: string): string {
  const first = numbers.split(/[,;\n]/)[0]?.replace(/\D/g, '') ?? '';
  if (first.length < 8) return '';
  return `https://wa.me/${first}?text=${encodeURIComponent(hello)}`;
}
