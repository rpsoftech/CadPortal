import { Component, effect, inject, input, signal } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { FormControl, ReactiveFormsModule } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MatCheckboxModule } from '@angular/material/checkbox';
import { MatProgressBarModule } from '@angular/material/progress-bar';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatSnackBar } from '@angular/material/snack-bar';
import { toApiError } from '../../core/errors';
import { ExhibitionMessages, ExhibitionsApi } from '../../core/exhibitions-api';
import { Observable } from 'rxjs';
import { ExhibitionChatComponent } from './exhibition-chat.component';

/**
 * An exhibition's WhatsApp wording: the OTP message, the welcome after a visit and the contact card.
 * Empty boxes use the default from Settings. Admins edit; everyone sees what goes out.
 */
@Component({
  selector: 'app-exhibition-messages',
  imports: [
    ExhibitionChatComponent,
    MatProgressBarModule,
    ReactiveFormsModule,
    MatButtonModule,
    MatCheckboxModule,
    MatFormFieldModule,
    MatInputModule,
  ],
  template: `
    @if (m.value(); as v) {
      <div class="cols">
        <form class="col" (submit)="$event.preventDefault(); save()">
          <mat-form-field appearance="outline">
            <mat-label>OTP message</mat-label>
            <textarea matInput rows="3" [formControl]="otp" [readonly]="!canEdit()"></textarea>
            <mat-hint>Must hold {{ '{' }}otp{{ '}' }}. Empty uses the Settings default.</mat-hint>
          </mat-form-field>
          <mat-form-field appearance="outline">
            <mat-label>Welcome message after the visit</mat-label>
            <textarea matInput rows="6" [formControl]="welcome" [readonly]="!canEdit()"></textarea>
            <mat-hint>Empty uses the Settings default.</mat-hint>
          </mat-form-field>
          <mat-form-field appearance="outline">
            <mat-label>Contact card name</mat-label>
            <input matInput [formControl]="cardName" [readonly]="!canEdit()" />
            <mat-hint>Sent as a contact after the welcome, so they can save your number</mat-hint>
          </mat-form-field>
          <mat-form-field appearance="outline">
            <mat-label>Contact card numbers</mat-label>
            <input
              matInput
              [formControl]="cardNumbers"
              [readonly]="!canEdit()"
              placeholder="+91 98765 43210, +91 98765 43211"
            />
            <mat-hint>Up to 3, with the country code. Empty uses the Settings default.</mat-hint>
          </mat-form-field>
          <div class="row wrap">
            @if (v.contact_card_file) {
              <span
                >Your card file: <span class="mono">{{ v.contact_card_file }}</span></span
              >
              @if (canEdit()) {
                <button matButton type="button" (click)="clearFile()" [disabled]="busy()">
                  Remove
                </button>
              }
            } @else {
              <span class="muted"
                >No card file uploaded: the card is made from the name and numbers.</span
              >
            }
            @if (canEdit()) {
              <button matButton type="button" (click)="vcf.click()" [disabled]="busy()">
                Upload a .vcf file
              </button>
              <input
                #vcf
                type="file"
                hidden
                accept=".vcf,text/vcard,text/x-vcard"
                aria-label="Contact card file"
                (change)="uploadFile($event)"
              />
            }
          </div>
          <mat-checkbox [formControl]="sendCard">
            Send the contact card (.vcf) after the welcome
          </mat-checkbox>
          <p class="muted small">
            If the card doesn't open well on phones, turn this off and put
            {{ '{' }}contact_name{{ '}' }} {{ '{' }}contact_numbers{{ '}' }} in the welcome instead.
            Settings has a button to send yourself a test card.
          </p>
          @if (busy()) {
            <mat-progress-bar mode="indeterminate" aria-label="Saving" />
          }
          @if (error()) {
            <div class="error-box" role="alert">{{ error() }}</div>
          }
          @if (canEdit()) {
            <div class="row">
              <button matButton="filled" type="submit" [disabled]="busy()">Save messages</button>
            </div>
          }
        </form>
        <div class="col">
          <h3>What goes out</h3>
          <p class="muted">With example values.</p>
          <pre class="preview" aria-label="OTP message preview">{{ v.preview_otp }}</pre>
          <pre class="preview" aria-label="Welcome message preview">{{ v.preview_welcome }}</pre>
          <p class="muted">
            Contact card{{ v.contact_card ? '' : ' (off)' }}:
            {{ v.effective_contact_name || 'none set' }}
            {{ v.effective_contact_numbers ? '· ' + v.effective_contact_numbers : '' }}
          </p>
          <h3>Tags you can use</h3>
          <ul class="tags">
            @for (p of v.placeholders; track p.tag) {
              <li>
                <code>{{ p.tag }}</code> {{ p.meaning }}
                <span class="muted">({{ p.example }})</span>
              </li>
            }
          </ul>
          <app-exhibition-chat
            [exhibitionId]="exhibitionId()"
            [numbers]="v.effective_contact_numbers"
            [canEdit]="canEdit()"
          />
        </div>
      </div>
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
      margin-top: 0;
    }
    .cols {
      display: flex;
      flex-wrap: wrap;
      gap: 24px;
    }
    .col {
      flex: 1 1 320px;
      display: flex;
      flex-direction: column;
      gap: 8px;
    }
    .preview {
      white-space: pre-wrap;
      font: inherit;
      padding: 8px 12px;
      border-radius: 8px;
      background: var(--mat-sys-surface-container);
      margin: 0 0 8px;
    }
    .tags {
      padding-left: 16px;
    }
  `,
})
export class ExhibitionMessagesComponent {
  private readonly api = inject(ExhibitionsApi);
  private readonly snack = inject(MatSnackBar);
  readonly exhibitionId = input.required<number>();
  readonly canEdit = input(false);
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  protected readonly otp = new FormControl('', { nonNullable: true });
  protected readonly welcome = new FormControl('', { nonNullable: true });
  protected readonly cardName = new FormControl('', { nonNullable: true });
  protected readonly cardNumbers = new FormControl('', { nonNullable: true });
  protected readonly sendCard = new FormControl(true, { nonNullable: true });
  protected readonly m = rxResource({
    params: () => this.exhibitionId(),
    stream: ({ params }) => this.api.exhibitionMessages(params),
  });

  constructor() {
    effect(() => {
      const v = this.m.value();
      if (!v) return;
      this.otp.setValue(v.otp_template);
      this.welcome.setValue(v.welcome_template);
      this.cardName.setValue(v.contact_name);
      this.cardNumbers.setValue(v.contact_numbers);
      this.sendCard.setValue(v.contact_card);
    });
  }

  save(): void {
    this.busy.set(true);
    this.error.set('');
    this.api
      .updateExhibitionMessages(this.exhibitionId(), {
        otp_template: this.otp.value,
        welcome_template: this.welcome.value,
        contact_name: this.cardName.value,
        contact_numbers: this.cardNumbers.value,
        contact_card: this.sendCard.value,
      })
      .subscribe({
        next: (v) => {
          this.m.set(v);
          this.busy.set(false);
          this.snack.open('Messages saved', 'OK', { duration: 3000 });
        },
        error: async (e) => {
          this.error.set((await toApiError(e)).message);
          this.busy.set(false);
        },
      });
  }

  uploadFile(ev: Event): void {
    const input = ev.target as HTMLInputElement;
    const file = input.files?.[0];
    input.value = '';
    if (!file) return;
    if (file.size > 100 * 1024) {
      this.error.set('The contact card file is at most 100 KB');
      return;
    }
    this.fileCall(
      this.api.setContactCardFile(this.exhibitionId(), file),
      'Contact card file saved',
    );
  }

  clearFile(): void {
    this.fileCall(this.api.clearContactCardFile(this.exhibitionId()), 'Contact card file removed');
  }

  private fileCall(call: Observable<ExhibitionMessages>, done: string): void {
    this.busy.set(true);
    this.error.set('');
    call.subscribe({
      next: (v) => {
        this.m.set(v);
        this.busy.set(false);
        this.snack.open(done, 'OK', { duration: 3000 });
      },
      error: async (e) => {
        this.error.set((await toApiError(e)).message);
        this.busy.set(false);
      },
    });
  }
}
