import { Component, DestroyRef, ElementRef, inject, signal, viewChild } from '@angular/core';
import { MatButtonModule } from '@angular/material/button';
import { MAT_DIALOG_DATA, MatDialogModule, MatDialogRef } from '@angular/material/dialog';
import { MatProgressBarModule } from '@angular/material/progress-bar';
import { Grip, Rect, defaultRect, dragRect, toSource } from './crop-rect';
import { SHRINK_MAX_EDGE, shrinkImage, shrunkSize } from './image-shrink';

export interface CardCropData {
  file: File;
}

/**
 * Crops a visiting card photo before it is sent: a card-shaped frame in the middle that staff move with a
 * finger and resize by its corners, a turn button, and "Use full photo". The result is a JPEG of the frame,
 * at most SHRINK_MAX_EDGE on its long side; Cancel closes with nothing.
 */
@Component({
  selector: 'app-card-crop-dialog',
  imports: [MatButtonModule, MatDialogModule, MatProgressBarModule],
  template: `
    <h2 mat-dialog-title>Crop the visiting card</h2>
    <mat-dialog-content>
      <p class="muted small">Move the frame onto the card and drag its corners to fit.</p>
      @if (!src()) {
        <mat-progress-bar mode="indeterminate" aria-label="Opening the photo" />
      }
      <div class="stage" #stage>
        @if (src(); as s) {
          <img #img [src]="s" alt="Visiting card photo" (load)="placed()" draggable="false" />
          @if (rect(); as r) {
            <div
              class="frame"
              [style.left.px]="r.x"
              [style.top.px]="r.y"
              [style.width.px]="r.w"
              [style.height.px]="r.h"
              (pointerdown)="grab($event, 'move')"
            >
              @for (g of corners; track g) {
                <span
                  class="grip"
                  [class]="'grip ' + g"
                  (pointerdown)="grab($event, g)"
                  aria-hidden="true"
                ></span>
              }
            </div>
          }
        }
      </div>
      @if (error()) {
        <div class="error-box" role="alert">{{ error() }}</div>
      }
    </mat-dialog-content>
    <mat-dialog-actions align="end">
      <button matButton type="button" mat-dialog-close>Cancel</button>
      <button matButton type="button" (click)="turn()" [disabled]="busy() || !src()">Turn</button>
      <button matButton type="button" (click)="full()" [disabled]="busy()">Use full photo</button>
      <button matButton="filled" type="button" (click)="crop()" [disabled]="busy() || !rect()">
        Use this part
      </button>
    </mat-dialog-actions>
  `,
  styles: `
    .stage {
      position: relative;
      display: inline-block;
      touch-action: none;
      user-select: none;
      line-height: 0;
    }
    /* The picture's box is exactly the drawn picture (no letterbox), so the frame maps to its pixels. */
    .stage img {
      display: block;
      max-width: min(560px, 88vw);
      max-height: 60vh;
    }
    .frame {
      position: absolute;
      border: 2px solid #fff;
      box-shadow: 0 0 0 9999px rgba(0, 0, 0, 0.5);
      cursor: move;
      touch-action: none;
    }
    .grip {
      position: absolute;
      width: 28px;
      height: 28px;
      margin: -14px;
      border-radius: 50%;
      background: #fff;
      border: 2px solid #762e42;
      touch-action: none;
    }
    .grip.nw {
      left: 0;
      top: 0;
    }
    .grip.ne {
      right: 0;
      top: 0;
    }
    .grip.sw {
      left: 0;
      bottom: 0;
    }
    .grip.se {
      right: 0;
      bottom: 0;
    }
  `,
})
export class CardCropDialogComponent {
  private readonly data = inject<CardCropData>(MAT_DIALOG_DATA);
  private readonly ref = inject(MatDialogRef<CardCropDialogComponent, File>);
  private readonly img = viewChild<ElementRef<HTMLImageElement>>('img');
  protected readonly corners: Grip[] = ['nw', 'ne', 'sw', 'se'];
  protected readonly src = signal('');
  protected readonly rect = signal<Rect | null>(null);
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  /** The photo, upright, as the browser decoded it; turned in quarter steps by Turn. */
  private bitmap: ImageBitmap | HTMLCanvasElement | null = null;

  constructor() {
    void this.open();
  }

  private async open(): Promise<void> {
    try {
      this.bitmap = await createImageBitmap(this.data.file, { imageOrientation: 'from-image' });
      await this.show();
    } catch {
      // A photo this browser cannot draw: send it whole instead.
      this.error.set('This photo cannot be cropped here. Use the full photo instead.');
    }
  }

  /** Shows the current picture, at a size light enough for the phone to move the frame smoothly. */
  private async show(): Promise<void> {
    const b = this.bitmap;
    if (!b) return;
    const { w, h } = shrunkSize(b.width, b.height, 1200);
    const c = document.createElement('canvas');
    c.width = w;
    c.height = h;
    c.getContext('2d')?.drawImage(b, 0, 0, w, h);
    // A data: address, which the site's content policy allows for pictures (blob: is not).
    this.rect.set(null);
    this.src.set(c.toDataURL('image/jpeg', 0.8));
  }

  /** The picture is on screen: put the frame in the middle. */
  protected placed(): void {
    const el = this.img()?.nativeElement;
    if (el) this.rect.set(defaultRect(el.clientWidth, el.clientHeight));
  }

  protected grab(ev: PointerEvent, grip: Grip): void {
    ev.preventDefault();
    ev.stopPropagation();
    const el = this.img()?.nativeElement;
    const start = this.rect();
    if (!el || !start) return;
    const target = ev.target as HTMLElement;
    target.setPointerCapture?.(ev.pointerId);
    const x0 = ev.clientX;
    const y0 = ev.clientY;
    const move = (e: PointerEvent) =>
      this.rect.set(
        dragRect(start, grip, e.clientX - x0, e.clientY - y0, el.clientWidth, el.clientHeight),
      );
    const up = () => {
      target.removeEventListener('pointermove', move);
      target.removeEventListener('pointerup', up);
      target.removeEventListener('pointercancel', up);
    };
    target.addEventListener('pointermove', move);
    target.addEventListener('pointerup', up);
    target.addEventListener('pointercancel', up);
  }

  /** Turns the photo a quarter to the right (a card photographed sideways). */
  protected async turn(): Promise<void> {
    const b = this.bitmap;
    if (!b) return;
    const c = document.createElement('canvas');
    c.width = b.height;
    c.height = b.width;
    const ctx = c.getContext('2d');
    if (!ctx) return;
    ctx.translate(c.width, 0);
    ctx.rotate(Math.PI / 2);
    ctx.drawImage(b, 0, 0);
    this.bitmap = c;
    await this.show();
  }

  protected async full(): Promise<void> {
    this.busy.set(true);
    this.ref.close(await shrinkImage(this.data.file));
  }

  protected async crop(): Promise<void> {
    const b = this.bitmap;
    const el = this.img()?.nativeElement;
    const r = this.rect();
    if (!b || !el || !r) return;
    this.busy.set(true);
    const s = toSource(r, el.clientWidth, b.width);
    const { w, h } = shrunkSize(s.w, s.h, SHRINK_MAX_EDGE);
    const c = document.createElement('canvas');
    c.width = w;
    c.height = h;
    c.getContext('2d')?.drawImage(b, s.x, s.y, s.w, s.h, 0, 0, w, h);
    const blob = await new Promise<Blob | null>((ok) => c.toBlob(ok, 'image/jpeg', 0.88));
    if (!blob) {
      this.busy.set(false);
      this.error.set('The crop could not be made. Use the full photo instead.');
      return;
    }
    const name = this.data.file.name.replace(/\.[^.]+$/, '') + '-card.jpg';
    this.ref.close(new File([blob], name, { type: 'image/jpeg' }));
  }
}
