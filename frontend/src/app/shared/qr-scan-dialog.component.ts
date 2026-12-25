import {
  AfterViewInit,
  Component,
  ElementRef,
  OnDestroy,
  inject,
  signal,
  viewChild,
} from '@angular/core';
import { MatButtonModule } from '@angular/material/button';
import { MAT_DIALOG_DATA, MatDialogModule, MatDialogRef } from '@angular/material/dialog';

export interface QrScanData {
  /** Keep scanning after a code (order entry); otherwise the dialog closes with the first code. */
  continuous?: boolean;
  /** Called for each new code in continuous mode. */
  onCode?: (code: string) => void;
  title?: string;
}

interface Detector {
  detect(source: HTMLVideoElement): Promise<{ rawValue: string }[]>;
}

/**
 * Reads the QR code on a design tag with the phone's or tablet's camera. Uses the browser's own
 * barcode reader where there is one (Chrome on Android), otherwise ZXing. The camera needs https.
 * The same code read again within two seconds is ignored, so holding a tag adds it once.
 */
@Component({
  selector: 'app-qr-scan-dialog',
  imports: [MatButtonModule, MatDialogModule],
  template: `
    <h2 mat-dialog-title>{{ data.title || 'Scan a tag' }}</h2>
    <mat-dialog-content class="col">
      <div class="frame">
        <video #video playsinline muted aria-label="Camera"></video>
      </div>
      @if (error()) {
        <div class="error-box" role="alert">{{ error() }}</div>
      } @else {
        <p class="muted">Hold the tag's QR code inside the frame.</p>
      }
      @if (data.continuous && scanned().length) {
        <p role="status">
          Added: <span class="mono">{{ scanned().join(', ') }}</span>
        </p>
      }
    </mat-dialog-content>
    <mat-dialog-actions align="end">
      <button matButton="filled" type="button" mat-dialog-close>
        {{ data.continuous ? 'Done' : 'Cancel' }}
      </button>
    </mat-dialog-actions>
  `,
  styles: `
    .col {
      display: flex;
      flex-direction: column;
      gap: 8px;
    }
    .frame {
      width: min(420px, 80vw);
      aspect-ratio: 4 / 3;
      background: #000;
      border-radius: 8px;
      overflow: hidden;
    }
    video {
      width: 100%;
      height: 100%;
      object-fit: cover;
    }
  `,
})
export class QrScanDialogComponent implements AfterViewInit, OnDestroy {
  protected readonly data = inject<QrScanData>(MAT_DIALOG_DATA);
  private readonly ref = inject(MatDialogRef<QrScanDialogComponent, string>);
  private readonly video = viewChild.required<ElementRef<HTMLVideoElement>>('video');
  protected readonly error = signal('');
  protected readonly scanned = signal<string[]>([]);
  private stream: MediaStream | null = null;
  private stopZxing: (() => void) | null = null;
  private timer: ReturnType<typeof setTimeout> | null = null;
  private last = '';
  private lastAt = 0;
  private closed = false;

  async ngAfterViewInit(): Promise<void> {
    if (!navigator.mediaDevices?.getUserMedia) {
      this.error.set(
        'This browser cannot use the camera here. The portal must be opened over https.',
      );
      return;
    }
    const BD = (window as unknown as { BarcodeDetector?: new (o: object) => Detector })
      .BarcodeDetector;
    try {
      if (BD) {
        this.stream = await navigator.mediaDevices.getUserMedia({
          video: { facingMode: 'environment' },
          audio: false,
        });
        const v = this.video().nativeElement;
        v.srcObject = this.stream;
        await v.play();
        const detector = new BD({ formats: ['qr_code'] });
        const tick = async () => {
          if (this.closed) return;
          try {
            const found = await detector.detect(v);
            if (found[0]?.rawValue) this.found(found[0].rawValue);
          } catch {
            // a frame that could not be read; try the next one
          }
          this.timer = setTimeout(tick, 200);
        };
        tick();
        return;
      }
      const { BrowserQRCodeReader } = await import('@zxing/browser');
      const reader = new BrowserQRCodeReader();
      const controls = await reader.decodeFromConstraints(
        { video: { facingMode: 'environment' }, audio: false },
        this.video().nativeElement,
        (result) => {
          if (result) this.found(result.getText());
        },
      );
      this.stopZxing = () => controls.stop();
      if (this.closed) this.stopZxing();
    } catch (e) {
      const name = (e as { name?: string })?.name;
      this.error.set(
        name === 'NotAllowedError'
          ? 'The camera was not allowed. Allow it for this site in the browser settings, then try again.'
          : 'The camera could not be started. Type the code instead.',
      );
    }
  }

  private found(raw: string): void {
    const code = raw.trim();
    if (!code || this.closed) return;
    const now = Date.now();
    if (code === this.last && now - this.lastAt < 2000) return;
    this.last = code;
    this.lastAt = now;
    if (!this.data.continuous) {
      this.ref.close(code);
      return;
    }
    navigator.vibrate?.(60);
    this.scanned.update((s) => [...s, code]);
    this.data.onCode?.(code);
  }

  ngOnDestroy(): void {
    this.closed = true;
    if (this.timer) clearTimeout(this.timer);
    this.stopZxing?.();
    this.stream?.getTracks().forEach((t) => t.stop());
  }
}
