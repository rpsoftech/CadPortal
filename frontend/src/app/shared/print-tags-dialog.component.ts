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
import { ExhibitionsApi, TagFormat, TagOutput } from '../core/exhibitions-api';
import { saveBlob } from './download';
import {
  cleanTagPrinter,
  DEFAULT_TAG_PRINTER,
  loadTagPrinter,
  saveTagPrinter,
  tagFileName,
  TagPrinterSetup,
} from './tag-printer';

export interface PrintTagsData {
  /** Print tags for these designs; without them the dialog asks for codes or a category. */
  designIds?: number[];
  /** What the ids are, for the heading ("3 selected designs", "LR0012"). */
  label?: string;
}

/** The most weights one 12 mm tag has room for. */
export const MAX_TAG_METALS = 2;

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
        Folding tag: two 27.7 mm halves and a blank tail; the QR code and code on both halves,
        {{ format.value === 'weights' ? 'two weights on the back' : 'the size on both' }}
      </mat-checkbox>
      <p class="muted">One 81 x 12 mm tag per page, for the thermal label printer.</p>
      <details class="setup" [open]="setupOpen()">
        <summary>Printer setup (saved on this computer)</summary>
        <div class="setup-grid">
          <mat-form-field appearance="outline" class="wide">
            <mat-label>Print as</mat-label>
            <mat-select [formControl]="output">
              <mat-option value="image">Picture PDF (best for label printers)</mat-option>
              <mat-option value="pdf">Plain PDF</mat-option>
              <mat-option value="png">PNG pictures (zip)</mat-option>
            </mat-select>
          </mat-form-field>
          <mat-form-field appearance="outline">
            <mat-label>Move right (mm)</mat-label>
            <input matInput type="number" step="0.5" min="-20" max="20" [formControl]="shiftX" />
            <mat-hint>Minus moves left</mat-hint>
          </mat-form-field>
          <mat-form-field appearance="outline">
            <mat-label>Move down (mm)</mat-label>
            <input matInput type="number" step="0.5" min="-20" max="20" [formControl]="shiftY" />
            <mat-hint>Minus moves up</mat-hint>
          </mat-form-field>
          <mat-form-field appearance="outline">
            <mat-label>Each half (mm)</mat-label>
            <input matInput type="number" step="0.1" min="10" max="60" [formControl]="half" />
          </mat-form-field>
          <mat-checkbox [formControl]="flip">Turn the tag upside down</mat-checkbox>
        </div>
        <button matButton="tonal" type="button" (click)="print(true)" [disabled]="busy()">
          Print a test label
        </button>
        <p class="muted">
          The test label has a box round the edge, a mark every 10 mm and lines at the folds. Print
          it, then move or turn the print until the box sits on the label.
        </p>
        <ul class="tips">
          <li>
            In the print window, set Scale to 100% or Actual size (not Fit), and Margins to None.
          </li>
          <li>
            In the Honeywell PC42t's Printing Preferences, set the label size to 81 mm wide and 12
            mm high, Orientation to Landscape, and no rotation.
          </li>
          <li>If the print is faint, raise Darkness in Printing Preferences.</li>
        </ul>
      </details>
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
    .tips {
      font-size: 0.85rem;
      color: var(--mat-sys-on-surface-variant);
    }
    .setup summary {
      cursor: pointer;
      font-weight: 500;
      margin-bottom: 8px;
    }
    .setup-grid {
      display: grid;
      grid-template-columns: repeat(auto-fill, minmax(140px, 1fr));
      gap: 4px 12px;
      align-items: center;
    }
    .setup-grid .wide {
      grid-column: 1 / -1;
    }
    .tips ul {
      margin: 4px 0 0;
      padding-left: 20px;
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

  private readonly saved = loadTagPrinter();
  protected readonly output = new FormControl<TagOutput>(this.saved.output, { nonNullable: true });
  protected readonly shiftX = new FormControl(this.saved.shift_x_mm, { nonNullable: true });
  protected readonly shiftY = new FormControl(this.saved.shift_y_mm, { nonNullable: true });
  protected readonly flip = new FormControl(this.saved.flip, { nonNullable: true });
  protected readonly half = new FormControl(this.saved.half_mm, { nonNullable: true });
  /** Open the setup until the person has changed it, so they see the test label first. */
  protected readonly setupOpen = signal(
    JSON.stringify(this.saved) === JSON.stringify(DEFAULT_TAG_PRINTER),
  );

  private setup(): TagPrinterSetup {
    const s = cleanTagPrinter({
      output: this.output.value,
      shift_x_mm: this.shiftX.value,
      shift_y_mm: this.shiftY.value,
      flip: this.flip.value,
      half_mm: this.half.value,
    });
    saveTagPrinter(s);
    return s;
  }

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

  print(test = false): void {
    this.busy.set(true);
    this.error.set('');
    const weights = this.format.value === 'weights';
    const setup = this.setup();
    const base = test ? 'test-tag' : weights ? 'weight-tags' : 'item-tags';
    this.ex
      .tagsPdf({
        ...setup,
        test,
        design_ids: this.data.designIds ?? [],
        codes: this.data.designIds?.length ? [] : parseTagCodes(this.codes.value),
        category_id: this.data.designIds?.length ? 0 : this.category.value,
        copies: Number(this.copies.value) || 1,
        format: this.format.value,
        metal_codes: weights ? this.picked() : [],
        layout: this.folded.value ? 'folded' : 'single',
      })
      .subscribe({
        next: (b) => {
          saveBlob(b, tagFileName(base, setup.output));
          if (test) this.busy.set(false);
          else this.ref.close();
        },
        error: async (e) => {
          this.error.set((await toApiError(e)).message);
          this.busy.set(false);
        },
      });
  }
}
