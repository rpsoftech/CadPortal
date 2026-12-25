import { Component, computed, inject, signal } from '@angular/core';
import { rxResource, toSignal } from '@angular/core/rxjs-interop';
import { FormControl, ReactiveFormsModule } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MatButtonToggleModule } from '@angular/material/button-toggle';
import { MatCheckboxModule } from '@angular/material/checkbox';
import { MAT_DIALOG_DATA, MatDialogModule, MatDialogRef } from '@angular/material/dialog';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatSelectModule } from '@angular/material/select';
import { ApiService } from '../core/api.service';
import { toApiError } from '../core/errors';
import { ExhibitionsApi, TagFormat } from '../core/exhibitions-api';
import { saveBlob } from './download';

export interface PrintTagsData {
  /** Print tags for these designs; without them the dialog asks for codes or a category. */
  designIds?: number[];
  /** What the ids are, for the heading ("3 selected designs", "LR0012"). */
  label?: string;
}

/**
 * The folding tag's print settings, kept on this computer: each printable half's length (measured
 * with a caliper on a printed tag, Dec 25: 27.6 mm each) and how far right the print moves (the
 * owner's PC42t printed 1.7 mm too far left).
 */
export interface TagPrintSettings {
  fold_mm: number;
  half2_mm: number;
  shift_mm: number;
}
export const DEFAULT_TAG_PRINT: TagPrintSettings = { fold_mm: 27.6, half2_mm: 27.6, shift_mm: 1.7 };
const LIMITS: Record<keyof TagPrintSettings, [number, number]> = {
  fold_mm: [10, 60],
  half2_mm: [10, 60],
  shift_mm: [-10, 10],
};
const PRINT_KEY = 'cadportal.tagPrint';

/** Keeps each setting within what the server takes, else its default. */
export function cleanTagPrint(
  v: Partial<Record<keyof TagPrintSettings, unknown>> | null,
): TagPrintSettings {
  const out = { ...DEFAULT_TAG_PRINT };
  for (const k of Object.keys(LIMITS) as (keyof TagPrintSettings)[]) {
    const raw = v?.[k];
    const n = raw === null || raw === undefined || raw === '' ? NaN : Number(raw);
    const [lo, hi] = LIMITS[k];
    if (Number.isFinite(n) && n >= lo && n <= hi) out[k] = n;
  }
  return out;
}

export function loadTagPrint(
  store: Pick<Storage, 'getItem'> | undefined = globalThis.localStorage,
): TagPrintSettings {
  try {
    const raw = store?.getItem(PRINT_KEY);
    return cleanTagPrint(raw ? JSON.parse(raw) : null);
  } catch {
    return { ...DEFAULT_TAG_PRINT };
  }
}

export function saveTagPrint(
  v: TagPrintSettings,
  store: Pick<Storage, 'setItem'> | undefined = globalThis.localStorage,
): void {
  try {
    store?.setItem(PRINT_KEY, JSON.stringify(v));
  } catch {
    // Storage can be refused (private window); the settings then last for this print only.
  }
}

/** The most weights one 12 mm folding tag has room for: two on each half. */
export const MAX_TAG_METALS = 4;

/** Splits typed or pasted codes on new lines, commas and spaces. */
export function parseTagCodes(text: string): string[] {
  return text
    .split(/[\s,;]+/)
    .map((c) => c.trim())
    .filter(Boolean);
}

/**
 * Prints item tags for the thermal label printer, one 81 x 12 mm tag per page: the QR code (the
 * design code only) and the code in large type, with either the size or the weight in up to two
 * metals the person picks.
 */
@Component({
  selector: 'app-print-tags-dialog',
  imports: [
    ReactiveFormsModule,
    MatButtonModule,
    MatButtonToggleModule,
    MatCheckboxModule,
    MatDialogModule,
    MatFormFieldModule,
    MatInputModule,
    MatSelectModule,
  ],
  template: `
    <h2 mat-dialog-title>Print tags{{ data.label ? ': ' + data.label : '' }}</h2>
    <mat-dialog-content class="col">
      <mat-button-toggle-group [formControl]="format" aria-label="Tag type">
        <mat-button-toggle value="item">Code and size</mat-button-toggle>
        <mat-button-toggle value="weights">Code and weights</mat-button-toggle>
      </mat-button-toggle-group>

      @if (!data.designIds?.length) {
        <mat-form-field appearance="outline">
          <mat-label>Design codes</mat-label>
          <textarea
            matInput
            rows="3"
            [formControl]="codes"
            class="mono"
            placeholder="Lakshmiji-1-1, Lakshmiji-1-2"
          ></textarea>
          <mat-hint>One per line, or separated by commas</mat-hint>
        </mat-form-field>
        <mat-form-field appearance="outline">
          <mat-label>Or a whole category</mat-label>
          <mat-select [formControl]="category">
            <mat-option [value]="0">None</mat-option>
            @for (c of categories.value() ?? []; track c.id) {
              <mat-option [value]="c.id">{{ c.name }}</mat-option>
            }
          </mat-select>
        </mat-form-field>
      }

      @if (format.value === 'weights') {
        <fieldset class="metals">
          <legend>Weights to print (up to {{ max }})</legend>
          @for (m of metals(); track m.code) {
            <mat-checkbox
              [checked]="picked().includes(m.code)"
              [disabled]="!picked().includes(m.code) && picked().length >= max"
              (change)="toggle(m.code, $event.checked)"
              >{{ m.code }}</mat-checkbox
            >
          }
          <p class="muted">
            Gross weight of the design's first variation, as the catalog works it out.
          </p>
        </fieldset>
      }

      <mat-form-field appearance="outline" class="copies">
        <mat-label>Tags per design</mat-label>
        <input matInput type="number" min="1" max="50" [formControl]="copies" />
      </mat-form-field>
      <mat-checkbox [formControl]="folded">
        Folding tag: two halves and a blank tail; the QR code and code on both halves,
        {{
          format.value === 'weights'
            ? 'weights 1 and 3 on the front, 2 and 4 on the back'
            : 'the size on both'
        }}
      </mat-checkbox>
      <div class="row">
        <mat-form-field appearance="outline" class="num">
          <mat-label>Move right (mm)</mat-label>
          <input matInput type="number" step="0.1" min="-10" max="10" [formControl]="shift" />
          <mat-hint>Minus moves left</mat-hint>
        </mat-form-field>
        @if (folded.value) {
          <mat-form-field appearance="outline" class="num">
            <mat-label>First half (mm)</mat-label>
            <input matInput type="number" step="0.1" min="10" max="60" [formControl]="fold" />
          </mat-form-field>
          <mat-form-field appearance="outline" class="num">
            <mat-label>Second half (mm)</mat-label>
            <input matInput type="number" step="0.1" min="10" max="60" [formControl]="half2" />
          </mat-form-field>
        }
      </div>
      <p class="muted">
        One 81 x 12 mm tag per page. To print: Scale 100% (Actual size), Margins None, and the
        printer's own media width set to the label (81 mm). The move and the halves are saved on
        this computer.
      </p>
      @if (error()) {
        <div class="error-box" role="alert">{{ error() }}</div>
      }
    </mat-dialog-content>
    <mat-dialog-actions align="end">
      <button matButton type="button" mat-dialog-close>Cancel</button>
      <button matButton="filled" type="button" (click)="print()" [disabled]="busy() || !ready()">
        Download PDF
      </button>
    </mat-dialog-actions>
  `,
  styles: `
    .col {
      display: flex;
      flex-direction: column;
      gap: 8px;
      min-width: min(440px, 80vw);
    }
    .metals {
      border: 1px solid var(--mat-sys-outline-variant);
      border-radius: 8px;
      display: flex;
      flex-wrap: wrap;
      gap: 4px 12px;
    }
    .row {
      display: flex;
      flex-wrap: wrap;
      gap: 4px 12px;
    }
    .num {
      max-width: 150px;
    }
    .copies {
      max-width: 160px;
    }
  `,
})
export class PrintTagsDialogComponent {
  protected readonly data = inject<PrintTagsData>(MAT_DIALOG_DATA);
  private readonly ref = inject(MatDialogRef<PrintTagsDialogComponent>);
  private readonly api = inject(ApiService);
  private readonly ex = inject(ExhibitionsApi);
  protected readonly max = MAX_TAG_METALS;
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  protected readonly picked = signal<string[]>([]);

  protected readonly format = new FormControl<TagFormat>('item', { nonNullable: true });
  protected readonly codes = new FormControl('', { nonNullable: true });
  protected readonly category = new FormControl(0, { nonNullable: true });
  protected readonly copies = new FormControl(1, { nonNullable: true });
  protected readonly folded = new FormControl(true, { nonNullable: true });
  private readonly saved = loadTagPrint();
  protected readonly fold = new FormControl(this.saved.fold_mm, { nonNullable: true });
  protected readonly half2 = new FormControl(this.saved.half2_mm, { nonNullable: true });
  protected readonly shift = new FormControl(this.saved.shift_mm, { nonNullable: true });

  protected readonly categories = rxResource({ stream: () => this.api.categories() });
  private readonly metalList = rxResource({ stream: () => this.api.metals() });
  protected readonly metals = computed(() =>
    (this.metalList.value() ?? []).filter((m) => m.active),
  );

  private readonly formatValue = toSignal(this.format.valueChanges, {
    initialValue: this.format.value,
  });
  private readonly codesValue = toSignal(this.codes.valueChanges, { initialValue: '' });
  private readonly categoryValue = toSignal(this.category.valueChanges, { initialValue: 0 });
  protected readonly ready = computed(() => {
    const what =
      !!this.data.designIds?.length ||
      parseTagCodes(this.codesValue()).length > 0 ||
      this.categoryValue() > 0;
    return what && (this.formatValue() === 'item' || this.picked().length > 0);
  });

  toggle(code: string, on: boolean): void {
    this.picked.update((p) =>
      on
        ? p.includes(code)
          ? p
          : [...p, code].slice(0, MAX_TAG_METALS)
        : p.filter((c) => c !== code),
    );
  }

  /** The print settings as typed, kept for this computer. */
  private settings(): TagPrintSettings {
    const v = cleanTagPrint({
      fold_mm: this.fold.value,
      half2_mm: this.half2.value,
      shift_mm: this.shift.value,
    });
    saveTagPrint(v);
    return v;
  }

  print(): void {
    this.busy.set(true);
    this.error.set('');
    const weights = this.format.value === 'weights';
    this.ex
      .tagsPdf({
        design_ids: this.data.designIds ?? [],
        codes: this.data.designIds?.length ? [] : parseTagCodes(this.codes.value),
        category_id: this.data.designIds?.length ? 0 : this.category.value,
        copies: Number(this.copies.value) || 1,
        format: this.format.value,
        metal_codes: weights ? this.picked() : [],
        layout: this.folded.value ? 'folded' : 'single',
        ...this.settings(),
      })
      .subscribe({
        next: (b) => {
          saveBlob(b, weights ? 'weight-tags.pdf' : 'item-tags.pdf');
          this.ref.close();
        },
        error: async (e) => {
          this.error.set((await toApiError(e)).message);
          this.busy.set(false);
        },
      });
  }
}
