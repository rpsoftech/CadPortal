import { Component, computed, inject, signal } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import {
  AbstractControl,
  FormControl,
  FormGroup,
  ReactiveFormsModule,
  ValidationErrors,
  Validators,
} from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MAT_DIALOG_DATA, MatDialogModule, MatDialogRef } from '@angular/material/dialog';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatSelectModule } from '@angular/material/select';
import { ApiService } from '../core/api.service';
import { toApiError } from '../core/errors';
import { Category, TAG_GROUPS, Tag } from '../core/models';

/** The code after the last number handed out in a category, for example LR0007. */
export function nextDesignCode(prefix: string, lastNumber: number): string {
  return `${prefix}${String(lastNumber + 1).padStart(4, '0')}`;
}

/**
 * The one format for a typed design code (the server checks the same): letters and digits in
 * groups joined by single hyphens or underscores, 2 to 40 characters, not ending like a
 * variation code (-V1). Surrounding spaces are trimmed first.
 */
export const MANUAL_CODE_RE = /^(?!.*-[Vv][0-9]+$)(?=.{2,40}$)[A-Za-z0-9]+(?:[-_][A-Za-z0-9]+)*$/;
function manualCodeValidator(c: AbstractControl<string>): ValidationErrors | null {
  const v = (c.value ?? '').trim();
  return v === '' || MANUAL_CODE_RE.test(v) ? null : { code: true };
}

export interface NewDesignData {
  categories: Category[];
  tags: Tag[];
  /** When set, the dialog edits this design instead of creating one. The code is fixed. */
  design?: {
    id: number;
    code: string;
    name: string;
    categoryId: number;
    tagIds: number[];
    size?: string;
  };
}

@Component({
  selector: 'app-new-design-dialog',
  imports: [
    ReactiveFormsModule,
    MatDialogModule,
    MatButtonModule,
    MatFormFieldModule,
    MatInputModule,
    MatSelectModule,
  ],
  template: `
    <h2 mat-dialog-title>{{ data.design ? 'Edit ' + data.design.code : 'New master design' }}</h2>
    <form [formGroup]="form" (ngSubmit)="save()">
      <mat-dialog-content class="col">
        <mat-form-field appearance="outline">
          <mat-label>Name</mat-label>
          <input matInput formControlName="name" />
        </mat-form-field>
        <mat-form-field appearance="outline">
          <mat-label>Category</mat-label>
          <mat-select formControlName="categoryId">
            @for (c of data.categories; track c.id) {
              <mat-option
                [value]="c.id"
                [disabled]="!data.design && !c.code_prefix && !typedCode()"
              >
                {{ c.name
                }}{{ data.design || c.code_prefix ? '' : ' (no code prefix yet: type a code)' }}
              </mat-option>
            }
          </mat-select>
          <mat-error>Choose a category</mat-error>
        </mat-form-field>
        @if (!data.design) {
          <mat-form-field appearance="outline">
            <mat-label>Design code (optional)</mat-label>
            <input
              matInput
              formControlName="code"
              class="mono"
              autocomplete="off"
              placeholder="Lakshmiji-1-1"
            />
            <mat-hint
              >Leave empty for the next automatic code. Letters and digits joined by - or _, no
              spaces.</mat-hint
            >
            <mat-error
              >Letters and digits joined by single - or _, no spaces, not ending in -V1</mat-error
            >
          </mat-form-field>
          <p class="code-note" aria-live="polite">
            @if (typedCode(); as typed) {
              Design code: <strong class="mono">{{ typed }}</strong> (as typed; it cannot be changed
              later)
            } @else if (nextCode(); as next) {
              Design code: <strong class="mono">{{ next }}</strong> (assigned automatically)
            } @else {
              Choose a category: the design code is assigned automatically from its prefix, or type
              one above.
            }
          </p>
        }
        <mat-form-field appearance="outline">
          <mat-label>Default size (optional)</mat-label>
          <input
            matInput
            formControlName="size"
            maxlength="40"
            autocomplete="off"
            placeholder="6 inch"
          />
          <mat-hint>For reference: printed on order slips and tags</mat-hint>
        </mat-form-field>
        <mat-form-field appearance="outline">
          <mat-label>Tags</mat-label>
          <mat-select formControlName="tagIds" multiple>
            @for (g of groups; track g.name) {
              @if (g.tags.length) {
                <mat-optgroup [label]="g.name">
                  @for (t of g.tags; track t.id) {
                    <mat-option [value]="t.id">{{ t.name }}</mat-option>
                  }
                </mat-optgroup>
              }
            }
          </mat-select>
        </mat-form-field>
        @if (error()) {
          <div class="error-box">{{ error() }}</div>
        }
      </mat-dialog-content>
      <mat-dialog-actions align="end">
        <button mat-button type="button" mat-dialog-close>Cancel</button>
        <button mat-flat-button type="submit" [disabled]="form.invalid || busy()">
          {{ data.design ? 'Save' : 'Create' }}
        </button>
      </mat-dialog-actions>
    </form>
  `,
  styles: `
    .col {
      display: flex;
      flex-direction: column;
      gap: 4px;
      min-width: 340px;
    }
    .code-note {
      margin: 0 0 8px;
    }
  `,
})
export class NewDesignDialogComponent {
  protected readonly data = inject<NewDesignData>(MAT_DIALOG_DATA);
  private readonly ref = inject(MatDialogRef<NewDesignDialogComponent, string>);
  private readonly api = inject(ApiService);

  protected readonly busy = signal(false);
  protected readonly error = signal('');
  protected readonly groups = TAG_GROUPS.map((name) => ({
    name,
    tags: this.data.tags.filter((t) => t.tag_group === name),
  }));

  protected readonly form = new FormGroup({
    code: new FormControl('', {
      nonNullable: true,
      validators: [manualCodeValidator],
    }),
    name: new FormControl(this.data.design?.name ?? '', { nonNullable: true }),
    categoryId: new FormControl<number | null>(
      this.data.design?.categoryId ?? null,
      Validators.required,
    ),
    tagIds: new FormControl<number[]>(this.data.design?.tagIds ?? [], { nonNullable: true }),
    size: new FormControl(this.data.design?.size ?? '', {
      nonNullable: true,
      validators: [Validators.maxLength(40)],
    }),
  });

  private readonly codeValue = toSignal(this.form.controls.code.valueChanges, { initialValue: '' });
  /** The typed code, trimmed, when it is valid; empty means automatic. */
  protected readonly typedCode = computed(() => {
    const c = this.codeValue().trim();
    return c && MANUAL_CODE_RE.test(c) ? c : '';
  });

  private readonly selectedCategory = toSignal(this.form.controls.categoryId.valueChanges, {
    initialValue: this.form.controls.categoryId.value,
  });
  /** The code the next design in the chosen category will get (the server decides for real). */
  protected readonly nextCode = computed(() => {
    const c = this.data.categories.find((x) => x.id === this.selectedCategory());
    return c?.code_prefix ? nextDesignCode(c.code_prefix, c.next_seq) : null;
  });

  save(): void {
    if (this.form.invalid) return;
    const v = this.form.getRawValue();
    this.busy.set(true);
    this.error.set('');
    const design = this.data.design;
    const body = {
      name: v.name.trim(),
      category_id: v.categoryId!,
      tag_ids: v.tagIds,
      size: v.size.trim(),
    };
    const code = v.code.trim();
    const req = design
      ? this.api.updateDesign(design.id, body)
      : this.api.createDesign(code ? { ...body, code } : body);
    req.subscribe({
      next: (d) => this.ref.close(d.code),
      error: async (e) => {
        this.error.set((await toApiError(e)).message);
        this.busy.set(false);
      },
    });
  }
}
