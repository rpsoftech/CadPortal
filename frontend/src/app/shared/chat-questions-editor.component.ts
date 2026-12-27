import { Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { ChatField, ChatWording } from '../core/exhibitions-api';
import { CHAT_FIELD_LABELS, moveQuestion, unusedFields } from './chat-questions';

/**
 * The WhatsApp chat's questions in the order they are asked, each filling one detail, and the closing
 * line. An empty list uses the default shown as `fallback`.
 */
@Component({
  selector: 'app-chat-questions-editor',
  imports: [FormsModule, MatButtonModule, MatFormFieldModule, MatInputModule],
  template: `
    <ol class="qs">
      @for (
        q of value().questions;
        track q.field;
        let i = $index;
        let first = $first;
        let last = $last
      ) {
        <li>
          <mat-form-field appearance="outline" class="grow">
            <mat-label
              >Question {{ i + 1 }}: fills the {{ label(q.field).toLowerCase() }}</mat-label
            >
            <input
              matInput
              [ngModel]="q.text"
              (ngModelChange)="setText(i, $event)"
              [readonly]="readonly()"
              maxlength="1000"
            />
          </mat-form-field>
          @if (!readonly()) {
            <button
              matIconButton
              type="button"
              [disabled]="first"
              (click)="move(i, -1)"
              [attr.aria-label]="'Move question ' + (i + 1) + ' up'"
            >
              ↑
            </button>
            <button
              matIconButton
              type="button"
              [disabled]="last"
              (click)="move(i, 1)"
              [attr.aria-label]="'Move question ' + (i + 1) + ' down'"
            >
              ↓
            </button>
            <button
              matIconButton
              type="button"
              (click)="remove(i)"
              [attr.aria-label]="'Remove question ' + (i + 1)"
            >
              ✕
            </button>
          }
        </li>
      }
    </ol>
    @if (!value().questions.length) {
      <p class="muted small">
        No questions of its own: these are asked.
        @for (q of fallback().questions; track q.field) {
          <br />{{ $index + 1 }}. {{ q.text }}
        }
      </p>
    }
    @if (!readonly()) {
      <div class="row wrap">
        @for (f of unused(); track f) {
          <button matButton type="button" (click)="add(f)">
            Ask the {{ label(f).toLowerCase() }}
          </button>
        }
        @if (!value().questions.length) {
          <button matButton type="button" (click)="copyDefault()">Start from these</button>
        }
      </div>
    }
    <mat-form-field appearance="outline">
      <mat-label>Closing line after the last answer</mat-label>
      <textarea
        matInput
        rows="2"
        [ngModel]="value().done"
        (ngModelChange)="emit({ questions: value().questions, done: $event })"
        [placeholder]="fallback().done"
        [readonly]="readonly()"
        maxlength="1000"
      ></textarea>
      <mat-hint>Empty uses the wording shown in the box.</mat-hint>
    </mat-form-field>
  `,
  styles: `
    .qs {
      padding-left: 20px;
      margin: 0;
    }
    .qs li {
      display: flex;
      align-items: center;
      gap: 4px;
    }
    .grow {
      flex: 1;
    }
    .wrap {
      flex-wrap: wrap;
      gap: 4px;
    }
    .small {
      font-size: 0.85em;
    }
  `,
})
export class ChatQuestionsEditorComponent {
  readonly value = input.required<ChatWording>();
  readonly fallback = input.required<ChatWording>();
  readonly readonly = input(false);
  readonly changed = output<ChatWording>();

  protected label(f: ChatField): string {
    return CHAT_FIELD_LABELS[f];
  }

  protected unused(): ChatField[] {
    return unusedFields(this.value().questions);
  }

  protected emit(w: ChatWording): void {
    this.changed.emit(w);
  }

  protected setText(i: number, text: string): void {
    const qs = this.value().questions.map((q, j) => (j === i ? { ...q, text } : q));
    this.emit({ ...this.value(), questions: qs });
  }

  protected move(i: number, by: -1 | 1): void {
    this.emit({ ...this.value(), questions: moveQuestion(this.value().questions, i, by) });
  }

  protected remove(i: number): void {
    this.emit({ ...this.value(), questions: this.value().questions.filter((_, j) => j !== i) });
  }

  protected add(field: ChatField): void {
    const def = this.fallback().questions.find((q) => q.field === field)?.text ?? '';
    this.emit({ ...this.value(), questions: [...this.value().questions, { field, text: def }] });
  }

  protected copyDefault(): void {
    this.emit({ ...this.value(), questions: this.fallback().questions.map((q) => ({ ...q })) });
  }
}
