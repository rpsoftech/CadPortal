import { Component, inject, signal } from '@angular/core';
import { FormControl, FormGroup, ReactiveFormsModule, Validators } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MAT_DIALOG_DATA, MatDialogModule, MatDialogRef } from '@angular/material/dialog';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { ApiService } from '../core/api.service';
import { toApiError } from '../core/errors';

export interface ChangeDesignCodeData {
  designId: number;
  code: string;
  variations: number;
}

/** What the dialog closes with after a change: the new number and what moved with it. */
export interface ChangeDesignCodeResult {
  code: string;
  orderLines: number;
}

/**
 * Admin only (Keyur, Dec 28): a new number for a design. Says plainly what follows the new number
 * and what keeps the old one.
 */
@Component({
  selector: 'app-change-design-code-dialog',
  imports: [
    ReactiveFormsModule,
    MatDialogModule,
    MatButtonModule,
    MatFormFieldModule,
    MatInputModule,
  ],
  template: `
    <h2 mat-dialog-title>Change the number of {{ data.code }}</h2>
    <form [formGroup]="form" (ngSubmit)="save()">
      <mat-dialog-content class="col">
        <mat-form-field appearance="outline">
          <mat-label>New design number</mat-label>
          <input matInput formControlName="code" autocomplete="off" cdkFocusInitial />
          <mat-hint>Letters and digits joined by - or _, for example Lakshmiji-2-1</mat-hint>
        </mat-form-field>
        <ul class="small">
          <li>
            {{ data.code }} keeps finding this design: printed tags still scan, and no other design
            can take that number.
          </li>
          @if (data.variations) {
            <li>
              Its {{ data.variations }} variation{{ data.variations === 1 ? '' : 's' }} take the new
              number too (new-V1 and so on).
            </li>
          }
          <li>Stall orders with this design show the new number from now on.</li>
          <li>
            Tags already printed, WhatsApp messages already sent and production orders already made
            keep the old number. Print new tags if the old ones should go.
          </li>
        </ul>
        @if (error()) {
          <div class="error-box" role="alert">{{ error() }}</div>
        }
      </mat-dialog-content>
      <mat-dialog-actions align="end">
        <button matButton type="button" mat-dialog-close>Cancel</button>
        <button matButton="filled" type="submit" [disabled]="busy() || code.invalid">
          Change the number
        </button>
      </mat-dialog-actions>
    </form>
  `,
  styles: `
    .small {
      font-size: 0.9em;
      padding-left: 18px;
    }
  `,
})
export class ChangeDesignCodeDialogComponent {
  protected readonly data = inject<ChangeDesignCodeData>(MAT_DIALOG_DATA);
  private readonly api = inject(ApiService);
  private readonly ref = inject(
    MatDialogRef<ChangeDesignCodeDialogComponent, ChangeDesignCodeResult>,
  );
  protected readonly code = new FormControl(this.data.code, {
    nonNullable: true,
    validators: [Validators.required, Validators.maxLength(40)],
  });
  protected readonly form = new FormGroup({ code: this.code });
  protected readonly busy = signal(false);
  protected readonly error = signal('');

  protected save(): void {
    const code = this.code.value.trim();
    if (!code) return;
    this.busy.set(true);
    this.error.set('');
    this.api.changeDesignCode(this.data.designId, code).subscribe({
      next: (r) => this.ref.close({ code: r.design.code, orderLines: r.order_lines_moved }),
      error: async (e) => {
        this.busy.set(false);
        this.error.set((await toApiError(e)).message);
      },
    });
  }
}
