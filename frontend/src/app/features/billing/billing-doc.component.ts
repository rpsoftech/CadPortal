import { Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { rxResource, toObservable, toSignal } from '@angular/core/rxjs-interop';
import { FormArray, FormControl, FormGroup, ReactiveFormsModule } from '@angular/forms';
import { MatAutocompleteModule } from '@angular/material/autocomplete';
import { MatButtonModule } from '@angular/material/button';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatProgressBarModule } from '@angular/material/progress-bar';
import { MatSelectModule } from '@angular/material/select';
import { MatSnackBar } from '@angular/material/snack-bar';
import { Router, RouterLink } from '@angular/router';
import {
  EMPTY,
  Observable,
  catchError,
  debounceTime,
  distinctUntilChanged,
  filter,
  finalize,
  firstValueFrom,
  map,
  of,
  switchMap,
  throwError,
} from 'rxjs';
import { ApiService } from '../../core/api.service';
import {
  BILLING_KINDS,
  BILLING_KIND_LABEL,
  BillingApi,
  BillingDoc,
  BillingInput,
  BillingItem,
  BillingKind,
  BillingStatus,
  isCodeOf,
  newClientRef,
} from '../../core/billing-api';
import { AuthService } from '../../core/auth.service';
import { LabourType, computeLine, computeTotals } from '../../core/billing-math';
import { toApiError } from '../../core/errors';
import {
  Customer,
  ExhibitionsApi,
  exhibitionToday,
  formatMobile,
} from '../../core/exhibitions-api';
import { saveBlob } from '../../shared/download';
import {
  LineForm,
  applyDesign,
  dropDesign,
  isBlank,
  lineInput,
  newLine,
  sameAsSent,
} from './billing-line';

/** No answer came back (or a proxy answered for a server that did not): it may have been done. */
const UNANSWERED = [0, 502, 504];

/**
 * A bill, a purchase or opening stock: the same lines for all three. A new one is typed line by line
 * (Enter in the labour box starts the next); a saved one prints its estimate slip, can be changed,
 * cancelled and brought back.
 */
@Component({
  selector: 'app-billing-doc',
  host: { '(window:beforeunload)': 'warnUnload($event)' },
  imports: [
    ReactiveFormsModule,
    RouterLink,
    MatAutocompleteModule,
    MatButtonModule,
    MatFormFieldModule,
    MatInputModule,
    MatProgressBarModule,
    MatSelectModule,
  ],
  template: `
    <div class="page">
      <p>
        <a routerLink="/billing" [queryParams]="{ kind: docKind() }">← Billing</a>
      </p>
      <h1>
        @if (doc(); as d) {
          {{ label() }} <span class="mono">{{ d.number }}</span>
          @if (d.status === 'cancelled') {
            <span class="muted"> (cancelled)</span>
          }
        } @else if (id()) {
          Billing entry
        } @else {
          New {{ label().toLowerCase() }}
        }
      </h1>

      @if (loading()) {
        <mat-progress-bar mode="indeterminate" aria-label="Loading" />
      }

      @if (id() && !doc()) {
        @if (error()) {
          <div class="error-box" role="alert">{{ error() }}</div>
        }
      } @else {
        <form [formGroup]="form" (ngSubmit)="save()" (keydown.enter)="noSubmit($event)">
          @if (docKind() !== 'opening') {
            <section aria-label="Party">
              @if (customer(); as c) {
                <div class="card row">
                  <div>
                    <strong>{{ c.name }}</strong>
                    <span class="mono">{{ c.mobile }}</span>
                  </div>
                  <span class="spacer"></span>
                  @if (!cancelled()) {
                    <button matButton type="button" (click)="clearCustomer()" [disabled]="busy()">
                      Change party
                    </button>
                  }
                </div>
              } @else {
                <div class="row party">
                  @if (!cancelled()) {
                    <mat-form-field appearance="outline" class="grow">
                      <mat-label>Find customer: mobile or name</mat-label>
                      <input
                        matInput
                        [formControl]="search"
                        [matAutocomplete]="cust"
                        autocomplete="off"
                        inputmode="search"
                      />
                      <mat-autocomplete
                        #cust="matAutocomplete"
                        (optionSelected)="pickCustomer($event.option.value)"
                      >
                        @for (c of matches(); track c.id) {
                          <mat-option [value]="c"
                            >{{ c.name }} · {{ fmt(c.mobile, c.country_code) }}
                            {{ c.city }}</mat-option
                          >
                        }
                      </mat-autocomplete>
                    </mat-form-field>
                  }
                  <mat-form-field appearance="outline" class="grow">
                    <mat-label>Party name</mat-label>
                    <input
                      matInput
                      formControlName="party_name"
                      maxlength="200"
                      autocomplete="off"
                    />
                  </mat-form-field>
                  <mat-form-field appearance="outline">
                    <mat-label>Party mobile</mat-label>
                    <input
                      matInput
                      formControlName="party_mobile"
                      inputmode="tel"
                      maxlength="30"
                      autocomplete="off"
                    />
                  </mat-form-field>
                </div>
              }
            </section>
          }
          <div class="row">
            <mat-form-field appearance="outline">
              <mat-label>Date</mat-label>
              <input matInput type="date" formControlName="doc_date" />
            </mat-form-field>
          </div>

          <div formArrayName="lines">
            @for (g of lines.controls; track g; let i = $index) {
              <div
                class="line"
                role="group"
                [attr.aria-label]="'Line ' + (i + 1)"
                [formGroupName]="i"
              >
                <span class="serial">{{ i + 1 }}.</span>
                <mat-form-field appearance="outline" class="item" subscriptSizing="dynamic">
                  <mat-label>Item</mat-label>
                  <input
                    matInput
                    formControlName="item_name"
                    maxlength="200"
                    autocomplete="off"
                    [matAutocomplete]="des"
                    [id]="'item-' + i"
                    (focus)="activeLine.set(i)"
                    (input)="typedItem(g)"
                    (blur)="matchCode(g)"
                  />
                  <mat-autocomplete
                    #des="matAutocomplete"
                    (optionSelected)="pickDesign(g, $event.option.value)"
                  >
                    @for (d of designs(); track d.code) {
                      <mat-option [value]="d.code">{{ d.code }} · {{ d.name }}</mat-option>
                    }
                  </mat-autocomplete>
                  @if (g.controls.design_code.value; as code) {
                    <mat-hint>Design {{ code }}</mat-hint>
                  }
                  <mat-error>{{ g.controls.item_name.errors?.['msg'] }}</mat-error>
                </mat-form-field>
                @if (docKind() === 'opening') {
                  <mat-form-field appearance="outline" class="cat" subscriptSizing="dynamic">
                    <mat-label>Category</mat-label>
                    <mat-select formControlName="category_id">
                      @for (c of categories.value(); track c.id) {
                        <mat-option [value]="c.id">{{ c.name }}</mat-option>
                      }
                    </mat-select>
                    <mat-error>{{ g.controls.category_id.errors?.['msg'] }}</mat-error>
                  </mat-form-field>
                  <mat-form-field appearance="outline" class="num" subscriptSizing="dynamic">
                    <mat-label>Pieces</mat-label>
                    <input
                      matInput
                      formControlName="pieces"
                      inputmode="numeric"
                      autocomplete="off"
                    />
                    <mat-error>{{ g.controls.pieces.errors?.['msg'] }}</mat-error>
                  </mat-form-field>
                }
                <mat-form-field appearance="outline" class="num" subscriptSizing="dynamic">
                  <mat-label>{{ g.controls.lock.value ? 'Purity (locked)' : 'Purity' }}</mat-label>
                  <input
                    matInput
                    formControlName="purity"
                    maxlength="20"
                    autocomplete="off"
                    [matAutocomplete]="pur"
                    [matAutocompleteDisabled]="!!g.controls.lock.value"
                    [readonly]="!!g.controls.lock.value"
                  />
                  <mat-autocomplete #pur="matAutocomplete">
                    @for (a of alloyCodes(); track a) {
                      <mat-option [value]="a">{{ a }}</mat-option>
                    }
                  </mat-autocomplete>
                  <mat-error>{{ g.controls.purity.errors?.['msg'] }}</mat-error>
                </mat-form-field>
                <mat-form-field appearance="outline" class="num" subscriptSizing="dynamic">
                  <mat-label>Metal</mat-label>
                  <mat-select formControlName="metal">
                    <mat-option value="gold">Gold</mat-option>
                    <mat-option value="silver">Silver</mat-option>
                  </mat-select>
                </mat-form-field>
                @for (f of numbers; track f.name) {
                  <mat-form-field appearance="outline" class="num" subscriptSizing="dynamic">
                    <mat-label>{{ f.label }}</mat-label>
                    <input
                      matInput
                      [formControlName]="f.name"
                      inputmode="decimal"
                      autocomplete="off"
                    />
                    <mat-error>{{ g.controls[f.name].errors?.['msg'] }}</mat-error>
                  </mat-form-field>
                }
                <mat-form-field appearance="outline" class="labour" subscriptSizing="dynamic">
                  <mat-label>Labour type</mat-label>
                  <mat-select formControlName="labour_type">
                    @for (t of labourTypes; track t.value) {
                      <mat-option [value]="t.value">{{ t.label }}</mat-option>
                    }
                  </mat-select>
                </mat-form-field>
                <mat-form-field appearance="outline" class="labour" subscriptSizing="dynamic">
                  <mat-label>Labour value</mat-label>
                  <input
                    matInput
                    formControlName="labour_value"
                    inputmode="decimal"
                    autocomplete="off"
                    (keydown.enter)="nextLine($event, i)"
                  />
                  <mat-hint>{{ labourNote(g) }}</mat-hint>
                  <mat-error>{{ g.controls.labour_value.errors?.['msg'] }}</mat-error>
                </mat-form-field>
                <div class="out">
                  <span class="muted">Fine g</span>
                  <span>{{ results()[i]?.fine_g ?? '–' }}</span>
                </div>
                <div class="out">
                  <span class="muted">Labour Rs</span>
                  <span>{{ results()[i]?.labour_rs ?? '–' }}</span>
                </div>
                @if (!cancelled()) {
                  <button
                    matIconButton
                    type="button"
                    class="rm"
                    (click)="removeLine(i)"
                    [disabled]="lines.length === 1 || busy()"
                    [attr.aria-label]="'Remove line ' + (i + 1)"
                  >
                    ✕
                  </button>
                }
              </div>
            }
          </div>
          @if (!cancelled()) {
            <button matButton type="button" (click)="addLine()" [disabled]="busy()">
              + Add line
            </button>
          }

          <section aria-label="Totals">
            <dl class="totals">
              <div>
                <dt>Fine gold g</dt>
                <dd>{{ totals().fine_gold_g }}</dd>
              </div>
              <div>
                <dt>Fine silver g</dt>
                <dd>{{ totals().fine_silver_g }}</dd>
              </div>
              <div>
                <dt>Labour Rs</dt>
                <dd>{{ totals().labour_rs }}</dd>
              </div>
              <div>
                <dt>Gross g</dt>
                <dd>{{ totals().gross_weight_g }}</dd>
              </div>
              <div>
                <dt>Net g</dt>
                <dd>{{ totals().net_weight_g }}</dd>
              </div>
              @if (totals().pieces) {
                <div>
                  <dt>Pieces</dt>
                  <dd>{{ totals().pieces }}</dd>
                </div>
              }
            </dl>
          </section>

          <mat-form-field appearance="outline" class="full">
            <mat-label>Notes</mat-label>
            <textarea matInput formControlName="notes" rows="2" maxlength="2000"></textarea>
          </mat-form-field>

          @if (error()) {
            <div class="error-box" role="alert">
              {{ error() }}
              @if (stale()) {
                <button matButton="outlined" type="button" (click)="reload()">
                  Reload (drops what you typed)
                </button>
              }
            </div>
          }
          <div class="row actions">
            @if (!cancelled()) {
              <button matButton="filled" type="submit" [disabled]="busy()">Save</button>
            }
            @if (doc(); as d) {
              <button matButton="outlined" type="button" (click)="slip(d)" [disabled]="printing()">
                Print slip
              </button>
              @if (d.status === 'active') {
                <button
                  matButton
                  type="button"
                  (click)="setStatus(d, 'cancelled')"
                  [disabled]="busy()"
                >
                  Cancel {{ label().toLowerCase() }}
                </button>
              } @else {
                <button
                  matButton
                  type="button"
                  (click)="setStatus(d, 'active')"
                  [disabled]="busy()"
                >
                  Bring back
                </button>
              }
              @if (form.dirty) {
                <span class="muted">The estimate slip prints what was last saved.</span>
              }
            }
          </div>
        </form>
      }
    </div>
  `,
  styles: `
    .card {
      border: 1px solid var(--mat-sys-outline-variant);
      border-radius: 8px;
      padding: 8px 12px;
      margin-bottom: 12px;
    }
    .spacer {
      flex: 1;
    }
    .grow {
      flex: 1;
      min-width: 220px;
    }
    .line {
      display: flex;
      flex-wrap: wrap;
      gap: 8px;
      align-items: flex-start;
      margin-bottom: 12px;
      padding: 10px;
      border: 1px solid var(--mat-sys-outline-variant);
      border-radius: 12px;
    }
    .serial {
      min-width: 2ch;
      padding-top: 16px;
      font-weight: 600;
    }
    .item {
      flex: 3 1 220px;
    }
    .cat {
      flex: 1 1 150px;
    }
    .num {
      flex: 1 1 100px;
      max-width: 140px;
    }
    .labour {
      flex: 1 1 140px;
      max-width: 180px;
    }
    .out {
      display: flex;
      flex-direction: column;
      min-width: 90px;
      padding-top: 6px;
      font-variant-numeric: tabular-nums;
    }
    .rm {
      margin-left: auto;
      margin-top: 6px;
    }
    .totals {
      display: flex;
      flex-wrap: wrap;
      gap: 12px 32px;
      margin: 12px 0;
    }
    .totals dt {
      color: var(--mat-sys-on-surface-variant);
    }
    .totals dd {
      margin: 0;
      font-size: 1.3rem;
      font-weight: 600;
      font-variant-numeric: tabular-nums;
    }
    .full {
      width: 100%;
    }
    .actions {
      margin: 8px 0 16px;
    }
    @media (max-width: 720px) {
      .line {
        display: grid;
        grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
      }
      .line mat-form-field {
        max-width: none;
        min-width: 0;
        width: 100%;
      }
      .serial,
      .item,
      .cat {
        grid-column: 1 / -1;
      }
      .serial {
        padding-top: 0;
      }
      .rm {
        grid-column: 2;
        justify-self: end;
      }
      .party mat-form-field {
        width: 100%;
      }
    }
  `,
})
export class BillingDocComponent {
  private readonly api = inject(BillingApi);
  private readonly customersApi = inject(ExhibitionsApi);
  private readonly masters = inject(ApiService);
  private readonly router = inject(Router);
  private readonly snack = inject(MatSnackBar);
  private readonly auth = inject(AuthService);
  /** Sent with every try to create this form's document. */
  private clientRef = '';
  /** A create was tried and not seen to succeed: the answer to the next may be that older one. */
  private tried = false;
  /** Counts the entries this page has shown: an answer meant for an earlier one is dropped. */
  private visit = 0;
  /** Design lookups still on their way; Save waits for them. */
  private readonly lookups = new Set<Promise<void>>();

  /** /billing/new/:kind */
  readonly kind = input<string>();
  /** /billing/:id */
  readonly id = input<string>();

  protected readonly fmt = formatMobile;
  protected readonly labourTypes: { value: LabourType; label: string }[] = [
    { value: 'per_gram', label: 'Per gram' },
    { value: 'fine', label: 'Fine' },
    { value: 'percent', label: 'Percentage' },
    { value: 'fixed', label: 'Fixed' },
  ];
  protected readonly numbers = [
    { name: 'gross_weight_g', label: 'Gross g' },
    { name: 'net_weight_g', label: 'Net g' },
    { name: 'touch', label: 'Touch %' },
    { name: 'wastage_pct', label: 'Wastage %' },
  ] as const;

  protected readonly doc = signal<BillingDoc | null>(null);
  protected readonly docKind = computed<BillingKind>(
    () => this.doc()?.kind ?? BILLING_KINDS.find((k) => k === this.kind()) ?? 'sale',
  );
  protected readonly label = computed(() => BILLING_KIND_LABEL[this.docKind()]);
  protected readonly cancelled = computed(() => this.doc()?.status === 'cancelled');
  protected readonly customer = signal<{ id: number; name: string; mobile: string } | null>(null);
  protected readonly busy = signal(false);
  protected readonly loading = signal(false);
  protected readonly printing = signal(false);
  protected readonly error = signal('');
  /** The last save met a newer copy (409). */
  protected readonly stale = signal(false);
  protected readonly activeLine = signal(0);

  protected readonly categories = rxResource({ stream: () => this.masters.categories() });
  private readonly alloys = rxResource({ stream: () => this.masters.metals() });
  protected readonly alloyCodes = computed(() =>
    (this.alloys.value() ?? []).filter((m) => m.active).map((m) => m.code),
  );

  protected readonly form = new FormGroup({
    party_name: new FormControl('', { nonNullable: true }),
    party_mobile: new FormControl('', { nonNullable: true }),
    doc_date: new FormControl(exhibitionToday(), { nonNullable: true }),
    notes: new FormControl('', { nonNullable: true }),
    lines: new FormArray<LineForm>([]),
  });
  protected get lines(): FormArray<LineForm> {
    return this.form.controls.lines;
  }

  private readonly rows = toSignal(
    this.form.controls.lines.valueChanges.pipe(map(() => this.lines.getRawValue())),
    { initialValue: this.form.controls.lines.getRawValue() },
  );
  protected readonly results = computed(() => this.rows().map(computeLine));
  protected readonly totals = computed(() => computeTotals(this.rows()));

  protected readonly search = new FormControl<string | Customer>('', { nonNullable: true });
  private readonly searchText = toSignal(this.search.valueChanges, { initialValue: '' });
  protected readonly matches = toSignal(
    toObservable(
      computed(() => {
        const q = this.searchText();
        return typeof q === 'string' ? q.trim() : '';
      }),
    ).pipe(
      debounceTime(200),
      distinctUntilChanged(),
      switchMap((q) =>
        q.length < 2
          ? of([] as Customer[])
          : this.customersApi.customers(q, 8).pipe(
              map((r) => r.items),
              catchError(() => of([] as Customer[])),
            ),
      ),
    ),
    { initialValue: [] as Customer[] },
  );

  private readonly activeText = computed(
    () => this.rows()[this.activeLine()]?.item_name.trim() ?? '',
  );
  protected readonly designs = toSignal(
    toObservable(this.activeText).pipe(
      debounceTime(200),
      distinctUntilChanged(),
      switchMap((q) => (q.length < 2 ? of([] as BillingItem[]) : this.lookUp(q))),
    ),
    { initialValue: [] as BillingItem[] },
  );

  constructor() {
    effect(() => {
      const id = this.id();
      this.kind();
      untracked(() => {
        // The page is reused when only the address changes: nothing of the entry before may stay.
        this.visit++;
        this.doc.set(null);
        this.error.set('');
        this.stale.set(false);
        this.busy.set(false);
        if (id) {
          this.load(+id);
          return;
        }
        this.loading.set(false);
        this.clientRef = newClientRef();
        this.tried = false;
        this.customer.set(null);
        this.lines.clear();
        this.unlock();
        this.search.setValue('');
        this.form.reset({ doc_date: exhibitionToday() });
        this.addLine(false);
        this.form.markAsPristine();
      });
    });
  }

  /** Drops the answer, good or bad, once the page shows another entry. */
  private here<T>(req: Observable<T>): Observable<T> {
    const visit = this.visit;
    return req.pipe(
      filter(() => visit === this.visit),
      catchError((e) => (visit === this.visit ? throwError(() => e) : EMPTY)),
    );
  }

  private lookUp(q: string) {
    return this.api.items(q).pipe(catchError(() => of([] as BillingItem[])));
  }

  protected labourNote(g: LineForm): string {
    switch (g.controls.labour_type.value) {
      case 'percent':
        return `${g.controls.labour_value.value.trim() || '0'} % adds to fine`;
      case 'fine':
        return 'g of fine for the line';
      case 'per_gram':
        return 'Rs per gram net';
      case 'fixed':
        return 'Rs for the line';
    }
  }

  protected typedItem(g: LineForm): void {
    dropDesign(g, this.docKind() === 'opening');
  }

  protected pickDesign(g: LineForm, code: string): void {
    const d = this.designs().find((x) => x.code === code);
    if (d) applyDesign(g, d);
  }

  /** A design code typed (or scanned) in full without picking it from the list. */
  protected matchCode(g: LineForm): void {
    const item = g.controls.item_name;
    const typed = item.value.trim();
    // a saved line nobody typed in is left as it is
    if (!item.dirty || !typed || g.controls.design_code.value || this.cancelled()) return;
    const lookup = firstValueFrom(this.lookUp(typed)).then((ds) => {
      const d = ds.find((x) => isCodeOf(x, typed));
      if (d && item.value.trim() === typed) applyDesign(g, d);
    });
    this.lookups.add(lookup);
    void lookup.finally(() => this.lookups.delete(lookup));
  }

  protected pickCustomer(c: Customer): void {
    this.customer.set({ id: c.id, name: c.name, mobile: formatMobile(c.mobile, c.country_code) });
    this.form.patchValue({ party_name: c.name, party_mobile: c.mobile });
    this.form.markAsDirty();
    this.search.setValue('');
  }

  protected clearCustomer(): void {
    this.customer.set(null);
    this.form.patchValue({ party_name: '', party_mobile: '' });
    this.form.markAsDirty();
  }

  protected addLine(focus = true): void {
    const above = this.lines.controls.at(-1)?.controls.metal.value ?? 'gold';
    this.lines.push(newLine(this.docKind() === 'opening', above));
    if (focus) {
      this.form.markAsDirty();
      this.focusItem(this.lines.length - 1);
    }
  }

  protected removeLine(i: number): void {
    this.lines.removeAt(i);
    this.form.markAsDirty();
  }

  private focusItem(i: number): void {
    setTimeout(() => document.getElementById('item-' + i)?.focus());
  }

  protected nextLine(ev: Event, i: number): void {
    ev.preventDefault();
    if (this.cancelled()) return;
    if (i === this.lines.length - 1) this.addLine();
    else this.focusItem(i + 1);
  }

  /** Enter in a box never saves by accident: only the Save button does. */
  protected noSubmit(ev: Event): void {
    if (ev.target instanceof HTMLInputElement) ev.preventDefault();
  }

  private load(id: number): void {
    this.loading.set(true);
    this.here(this.api.get(id)).subscribe({
      next: (d) => {
        this.apply(d);
        this.loading.set(false);
      },
      error: async (e) => {
        this.error.set((await toApiError(e)).message);
        this.loading.set(false);
      },
    });
  }

  protected reload(): void {
    this.load(this.doc()!.id);
  }

  private apply(d: BillingDoc): void {
    this.doc.set(d);
    this.error.set('');
    this.stale.set(false);
    this.customer.set(
      d.customer_id ? { id: d.customer_id, name: d.party_name, mobile: d.party_mobile } : null,
    );
    this.search.enable();
    this.form.enable();
    this.lines.clear();
    for (const l of d.lines) {
      const g = newLine(d.kind === 'opening', l.metal, l);
      this.lines.push(g);
      if (l.design_code) this.restoreLock(g, l.design_code);
    }
    this.form.patchValue({
      party_name: d.party_name,
      party_mobile: d.party_mobile,
      doc_date: d.doc_date,
      notes: d.notes,
    });
    if (d.status === 'cancelled') this.form.disable();
    this.form.markAsPristine();
  }

  private restoreLock(g: LineForm, code: string): void {
    this.lookUp(code).subscribe((ds) => {
      const d = ds.find((x) => isCodeOf(x, code));
      // only a purity that already is the design's alloy is fixed: a saved value is never changed
      if (d && d.locked_alloy === g.controls.purity.value) g.controls.lock.setValue(d.locked_alloy);
    });
  }

  protected async save(): Promise<void> {
    if (this.cancelled() || this.busy()) return;
    this.busy.set(true);
    this.error.set('');
    this.stale.set(false);
    if (this.lookups.size) {
      const visit = this.visit;
      this.lock();
      await Promise.all(this.lookups);
      if (visit !== this.visit) return;
      this.unlock(); // a locked form reports no errors; nothing can be typed before the next lock
    }
    const body = this.entered();
    if (!body) {
      this.busy.set(false);
      return;
    }
    this.lock();
    const d = this.doc();
    if (d) this.put(d, body);
    else this.post(body);
  }

  /** What was typed, or null (with the reason on screen) while it is not complete. */
  private entered(): BillingInput | null {
    for (let i = this.lines.length - 1; i >= 0 && this.lines.length > 1; i--) {
      if (isBlank(this.lines.at(i))) this.lines.removeAt(i);
    }
    const opening = this.docKind() === 'opening';
    const v = this.form.getRawValue();
    const c = this.customer();
    if (!opening && !c && !v.party_name.trim()) {
      this.error.set('Pick a customer or type the party name.');
      return null;
    }
    if (this.lines.invalid) {
      this.lines.markAllAsTouched();
      this.error.set('Some lines are not complete. Fix the marked boxes.');
      return null;
    }
    return {
      doc_date: v.doc_date || undefined,
      notes: v.notes.trim(),
      lines: this.lines.controls.map(lineInput),
      ...(opening
        ? {}
        : {
            customer_id: c?.id,
            party_name: v.party_name.trim(),
            party_mobile: v.party_mobile.trim(),
          }),
    };
  }

  private post(body: BillingInput): void {
    const again = this.tried;
    this.tried = true;
    this.here(
      this.api.create({ ...body, kind: this.docKind(), client_ref: this.clientRef }),
    ).subscribe({
      next: (saved) => {
        // An earlier try got through and the lines changed since: save the change as an edit.
        if (again && !sameAsSent(saved, body)) {
          this.doc.set(saved);
          // Anyone who changed it in between must not be overwritten: only an untouched bill is edited.
          if (saved.updated_at === saved.created_at) {
            this.put(saved, body);
            return;
          }
          // keep the first time stamp, so another Save without a reload is refused by the server
          this.doc.set({ ...saved, updated_at: saved.created_at });
          this.unlock();
          this.error.set(
            `${saved.number} was saved, then changed by someone else. Reload to see it.`,
          );
          this.stale.set(true);
          this.busy.set(false);
          return;
        }
        void this.done(saved);
      },
      error: (e) =>
        this.failed(
          e,
          'The server could not be reached. It may have been saved; pressing Save again is safe.',
        ),
    });
  }

  private put(d: BillingDoc, body: BillingInput): void {
    this.here(this.api.update(d.id, { ...body, updated_at: d.updated_at })).subscribe({
      next: (saved) => void this.done(saved),
      error: (e) =>
        this.failed(
          e,
          'The server could not be reached. It may have been saved: if Save then says it was changed, reload.',
        ),
    });
  }

  private async done(saved: BillingDoc): Promise<void> {
    this.snack.open(`${saved.number} saved`, 'OK', { duration: 3000 });
    if (this.id()) {
      this.apply(saved);
    } else {
      // stays busy and locked until the saved document's own page has taken over
      this.doc.set(saved);
      this.form.markAsPristine();
      const there = await this.router.navigate(['/billing', saved.id]).catch(() => false);
      if (!there) this.apply(saved);
    }
    this.busy.set(false);
  }

  private async failed(e: unknown, unanswered?: string): Promise<void> {
    const err = await toApiError(e);
    this.unlock();
    this.error.set((UNANSWERED.includes(err.status) && unanswered) || err.message);
    this.stale.set(err.status === 409 && !!this.doc());
    this.busy.set(false);
  }

  /** Nothing can be typed while a request is out, so nothing typed gets lost. */
  private lock(): void {
    this.form.disable();
    this.search.disable();
  }

  private unlock(): void {
    this.search.enable();
    if (this.cancelled()) this.form.disable();
    else this.form.enable();
  }

  canLeave(): boolean {
    return !this.unsaved() || confirm('Leave without saving? What you typed will be lost.');
  }

  protected warnUnload(e: Event): void {
    if (this.unsaved()) e.preventDefault();
  }

  /** Not once signed out: nothing may hold back the sign-in screen. */
  private unsaved(): boolean {
    return !!this.auth.user() && this.form.dirty;
  }

  protected setStatus(d: BillingDoc, status: BillingStatus): void {
    const lost = this.form.dirty ? ' Changes not saved will be lost.' : '';
    if (status === 'cancelled' && !confirm(`Cancel ${d.number}?${lost}`)) return;
    this.busy.set(true);
    this.lock();
    this.here(this.api.setStatus(d.id, status, d.updated_at)).subscribe({
      next: (saved) => {
        this.apply(saved);
        this.busy.set(false);
      },
      error: (e) => this.failed(e),
    });
  }

  protected slip(d: BillingDoc): void {
    if (this.printing()) return;
    this.printing.set(true);
    this.api
      .slip(d.id)
      .pipe(finalize(() => this.printing.set(false)))
      .subscribe({
        next: (b) => saveBlob(b, `${d.number}.pdf`),
        error: async (e) => this.snack.open((await toApiError(e)).message, 'OK'),
      });
  }
}
