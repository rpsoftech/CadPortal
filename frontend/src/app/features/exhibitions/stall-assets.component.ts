import { Component, inject, input, signal } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { HttpEventType } from '@angular/common/http';
import { FormControl, ReactiveFormsModule, Validators } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MAT_DIALOG_DATA, MatDialog, MatDialogModule } from '@angular/material/dialog';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatProgressBarModule } from '@angular/material/progress-bar';
import { MatSelectModule } from '@angular/material/select';
import { MatSnackBar } from '@angular/material/snack-bar';
import { toApiError } from '../../core/errors';
import { ExhibitionsApi, StallAsset } from '../../core/exhibitions-api';
import { shrinkImage } from '../../shared/image-shrink';
import { UPLOAD_IDLE, UploadView, uploadView } from '../../shared/upload-view';

/** Pictures go up at most this long on their long side: a QR code stays sharp, the file stays small. */
export const STALL_PICTURE_EDGE = 2000;
/** The picture types the server takes. */
const STALL_PICTURE_TYPES = ['image/jpeg', 'image/png', 'image/webp'];

/** One picture, as large as the screen allows, for the visitor to scan or read. */
@Component({
  selector: 'app-stall-asset-viewer',
  imports: [MatButtonModule, MatDialogModule],
  template: `
    <h2 mat-dialog-title>{{ a.title }}</h2>
    <mat-dialog-content class="view">
      <img [src]="a.view_url" [alt]="a.title" />
    </mat-dialog-content>
    <mat-dialog-actions align="end">
      <button matButton="filled" mat-dialog-close cdkFocusInitial>Close</button>
    </mat-dialog-actions>
  `,
  styles: `
    .view {
      display: flex;
      justify-content: center;
    }
    .view img {
      display: block;
      max-width: min(92vw, 900px);
      max-height: 72vh;
      background: #fff;
    }
  `,
})
export class StallAssetViewerComponent {
  protected readonly a = inject<StallAsset>(MAT_DIALOG_DATA);
}

/**
 * The stall's labelled pictures (Keyur, Dec 26): QR codes for the announcement group, for saving our
 * contact card, for a WhatsApp chat with us, or any other picture. Reception taps a tile to show it full
 * screen. Admins add pictures for this exhibition or for every exhibition, and remove them.
 */
@Component({
  selector: 'app-stall-assets',
  imports: [
    ReactiveFormsModule,
    MatButtonModule,
    MatFormFieldModule,
    MatInputModule,
    MatProgressBarModule,
    MatSelectModule,
  ],
  template: `
    @if (assets.value(); as list) {
      @if (list.length || canManage()) {
        <section class="assets" aria-label="Pictures to show a visitor">
          <h2>Show a visitor</h2>
          @if (!list.length) {
            <p class="muted">
              No pictures yet. Add one below, such as the QR code of your WhatsApp group.
            </p>
          }
          <div class="tiles">
            @for (a of list; track a.id) {
              <div class="tile">
                <button
                  type="button"
                  class="open"
                  (click)="show(a)"
                  [attr.aria-label]="'Show ' + a.title"
                >
                  <img [src]="a.view_url" alt="" />
                  <span>{{ a.title }}</span>
                </button>
                @if (canManage()) {
                  <div class="meta">
                    <span class="muted">{{
                      a.default ? 'Every exhibition' : 'This exhibition'
                    }}</span>
                    @if (removing() === a.id) {
                      <button matButton type="button" (click)="remove(a)">Yes, remove</button>
                      <button matButton type="button" (click)="removing.set(0)">Keep</button>
                    } @else {
                      <button matButton type="button" (click)="removing.set(a.id)">Remove</button>
                    }
                  </div>
                }
              </div>
            }
          </div>
          @if (canManage()) {
            <div class="add">
              <mat-form-field appearance="outline">
                <mat-label>Label</mat-label>
                <input matInput [formControl]="title" maxlength="80" />
                <mat-hint>For example: Join our WhatsApp group</mat-hint>
              </mat-form-field>
              <mat-form-field appearance="outline">
                <mat-label>Shown at</mat-label>
                <mat-select [formControl]="scope">
                  <mat-option value="this">This exhibition</mat-option>
                  <mat-option value="all">Every exhibition</mat-option>
                </mat-select>
              </mat-form-field>
              <!-- Not display:none: iPhone Safari will not open a picker for a hidden input. -->
              <input
                #pick
                class="hidden-file"
                type="file"
                accept="image/*"
                tabindex="-1"
                aria-hidden="true"
                (change)="add($event)"
              />
              <button
                matButton="outlined"
                type="button"
                [disabled]="title.invalid || upload().busy"
                (click)="pick.click()"
              >
                Add a picture
              </button>
              @if (title.invalid) {
                <span class="muted small">Type a label first.</span>
              }
            </div>
            @if (upload(); as u) {
              @if (u.busy) {
                <div role="status" aria-live="polite">
                  <span>{{ u.label }}</span>
                  <mat-progress-bar
                    aria-label="Upload progress"
                    [mode]="u.progress === null ? 'indeterminate' : 'determinate'"
                    [value]="u.progress ?? 0"
                  />
                </div>
              } @else if (u.error) {
                <div class="error-box" role="alert">The picture was not saved: {{ u.error }}</div>
              }
            }
          }
        </section>
      }
    }
  `,
  styles: `
    .assets {
      margin: 0 0 16px;
    }
    .assets h2 {
      margin: 0 0 8px;
      font-size: 1rem;
    }
    .tiles {
      display: flex;
      flex-wrap: wrap;
      gap: 8px;
    }
    .tile {
      display: flex;
      flex-direction: column;
      width: 132px;
    }
    .open {
      display: flex;
      flex-direction: column;
      align-items: center;
      gap: 4px;
      padding: 8px;
      border: 1px solid var(--mat-sys-outline-variant, #ccc);
      border-radius: 8px;
      background: transparent;
      color: inherit;
      font: inherit;
      cursor: pointer;
    }
    .open img {
      width: 112px;
      height: 112px;
      object-fit: contain;
      background: #fff;
    }
    .open span {
      text-align: center;
      font-size: 0.85rem;
    }
    .meta {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      font-size: 0.75rem;
    }
    .small {
      font-size: 0.85em;
    }
    .add {
      position: relative;
      display: flex;
      flex-wrap: wrap;
      gap: 8px;
      align-items: center;
      margin-top: 12px;
    }
    .hidden-file {
      position: absolute;
      width: 1px;
      height: 1px;
      opacity: 0;
      overflow: hidden;
      pointer-events: none;
    }
  `,
})
export class StallAssetsComponent {
  private readonly api = inject(ExhibitionsApi);
  private readonly dialog = inject(MatDialog);
  private readonly snack = inject(MatSnackBar);
  readonly exhibitionId = input.required<number>();
  /** Admins add and remove pictures; everyone else only shows them. */
  readonly canManage = input(false);
  private readonly reload = signal(0);
  protected readonly removing = signal(0);
  protected readonly upload = signal<UploadView>(UPLOAD_IDLE);
  protected readonly title = new FormControl('', {
    nonNullable: true,
    validators: [Validators.required, Validators.maxLength(80)],
  });
  protected readonly scope = new FormControl<'this' | 'all'>('this', { nonNullable: true });
  protected readonly assets = rxResource({
    params: () => ({ id: this.exhibitionId(), r: this.reload() }),
    stream: ({ params }) => this.api.stallAssets(params.id),
  });

  show(a: StallAsset): void {
    this.dialog.open(StallAssetViewerComponent, { data: a, maxWidth: '96vw' });
  }

  async add(ev: Event): Promise<void> {
    const input = ev.target as HTMLInputElement;
    const picked = input.files?.[0];
    input.value = ''; // the same file can be picked again
    const title = this.title.value.trim();
    if (!picked || !title) return;
    this.upload.set({ ...UPLOAD_IDLE, busy: true, label: 'Preparing the picture…' });
    // An iPhone may hand over a HEIC photo, which the server does not take: redraw it as a JPEG.
    const ok = STALL_PICTURE_TYPES.includes(picked.type);
    const file = await shrinkImage(picked, STALL_PICTURE_EDGE, !ok);
    if (!STALL_PICTURE_TYPES.includes(file.type)) {
      this.upload.set({
        ...UPLOAD_IDLE,
        error: 'pick a JPEG, PNG or WebP picture (this one could not be read)',
      });
      return;
    }
    const target = this.scope.value === 'all' ? 0 : this.exhibitionId();
    this.upload.set(uploadView(0, file.size));
    this.api.addStallAsset(target, title, file).subscribe({
      next: (e) => {
        if (e.type === HttpEventType.UploadProgress)
          this.upload.set(uploadView(e.loaded, e.total ?? file.size));
        else if (e.type === HttpEventType.Response) {
          this.upload.set(UPLOAD_IDLE);
          this.title.setValue('');
          this.snack.open(`${title} added`, 'OK', { duration: 3000 });
          this.reload.update((n) => n + 1);
        }
      },
      error: async (err: unknown) =>
        this.upload.set({ ...UPLOAD_IDLE, error: (await toApiError(err)).message }),
    });
  }

  remove(a: StallAsset): void {
    this.removing.set(0);
    this.api.deleteStallAsset(a.id).subscribe({
      next: () => {
        this.snack.open(`${a.title} removed`, 'OK', { duration: 3000 });
        this.reload.update((n) => n + 1);
      },
      error: async (err: unknown) => this.snack.open((await toApiError(err)).message, 'OK'),
    });
  }
}
