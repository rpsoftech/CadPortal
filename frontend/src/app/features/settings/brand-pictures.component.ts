import { HttpClient } from '@angular/common/http';
import { Component, inject, input, output, signal } from '@angular/core';
import { MatButtonModule } from '@angular/material/button';
import { finalize } from 'rxjs';
import { Brand, BrandPicture } from '../../core/brand.service';
import { toApiError } from '../../core/errors';

const PICTURES: { kind: BrandPicture; label: string; hint: string }[] = [
  { kind: 'paper', label: 'Logo on paper', hint: 'On job bags, slips, bills and posters.' },
  { kind: 'logo', label: 'Logo on the sign-in page', hint: 'Best on a clear background.' },
  { kind: 'mark', label: 'Small logo in the top bar', hint: 'Sits on the brand colour.' },
  {
    kind: 'icon',
    label: 'App icon',
    hint: 'Square, at least 192 x 192 pixels. For the browser tab and the app on a phone.',
  },
];

/** The firm's pictures on the Settings screen. Each is saved at once, apart from the form's Save. */
@Component({
  selector: 'app-brand-pictures',
  imports: [MatButtonModule],
  template: `
    @for (p of pictures; track p.kind) {
      <div class="picture" role="group" [attr.aria-label]="p.label">
        <div class="frame" [class.on-brand]="p.kind === 'mark'">
          @if (url(p.kind); as src) {
            <img [src]="src" [alt]="p.label" />
          } @else {
            <span class="none">None</span>
          }
        </div>
        <div class="text">
          <div>{{ p.label }}</div>
          <div class="muted small">{{ p.hint }}</div>
          <div class="row">
            <button matButton="tonal" type="button" [disabled]="!!busy()" (click)="file.click()">
              {{ url(p.kind) ? 'Change' : 'Add' }}
              <span class="sr-only">{{ p.label }}</span>
            </button>
            @if (url(p.kind)) {
              <button matButton type="button" [disabled]="!!busy()" (click)="remove(p.kind)">
                Remove <span class="sr-only">{{ p.label }}</span>
              </button>
            }
          </div>
          <input
            #file
            hidden
            type="file"
            accept="image/png,image/jpeg,image/webp"
            [attr.aria-label]="p.label + ' file'"
            (change)="upload(p.kind, file)"
          />
        </div>
      </div>
    }
    @if (error()) {
      <div class="error-box" role="alert">{{ error() }}</div>
    }
  `,
  styles: `
    .picture {
      display: flex;
      gap: 16px;
      align-items: center;
      margin-bottom: 12px;
    }
    .frame {
      flex: 0 0 96px;
      height: 96px;
      display: flex;
      align-items: center;
      justify-content: center;
      border: 1px solid var(--mat-sys-outline-variant);
      border-radius: 8px;
      background: #fff;
      color: #444;
    }
    .frame.on-brand {
      background: var(--brand-color);
      color: var(--brand-text-color);
    }
    .frame img {
      max-width: 80px;
      max-height: 80px;
    }
    .text {
      min-width: 0;
    }
    .small {
      font-size: 0.85em;
    }
  `,
})
export class BrandPicturesComponent {
  readonly brand = input.required<Brand>();
  readonly changed = output<Brand>();
  private readonly http = inject(HttpClient);
  protected readonly pictures = PICTURES;
  protected readonly busy = signal<BrandPicture | ''>('');
  protected readonly error = signal('');

  protected url(kind: BrandPicture): string {
    return this.brand()[`${kind}_url`];
  }

  protected upload(kind: BrandPicture, box: HTMLInputElement): void {
    const file = box.files?.[0];
    box.value = ''; // the same file can be picked again after an error
    if (!file) return;
    const body = new FormData();
    body.append('file', file);
    this.send(kind, this.http.put<Brand>(`/api/v1/settings/brand/${kind}`, body));
  }

  protected remove(kind: BrandPicture): void {
    this.send(kind, this.http.delete<Brand>(`/api/v1/settings/brand/${kind}`));
  }

  private send(kind: BrandPicture, req: ReturnType<HttpClient['put']>): void {
    this.busy.set(kind);
    this.error.set('');
    req.pipe(finalize(() => this.busy.set(''))).subscribe({
      next: (b) => this.changed.emit(b as Brand),
      error: async (e) => this.error.set((await toApiError(e)).message),
    });
  }
}
