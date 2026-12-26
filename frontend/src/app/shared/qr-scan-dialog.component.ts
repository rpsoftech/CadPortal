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
  /** Keep scanning after a code; otherwise the dialog closes with the first code (the default). */
  continuous?: boolean;
  /** Called for each new code in continuous mode. */
  onCode?: (code: string) => void;
  title?: string;
}

interface Detector {
  detect(source: HTMLVideoElement | HTMLCanvasElement): Promise<{ rawValue: string }[]>;
}
interface CanvasReader {
  decodeFromCanvas(canvas: HTMLCanvasElement): { getText(): string };
}

/** How often a frame is read, in ms: fast enough to feel instant, light enough for a phone. */
export const SCAN_EVERY_MS = 60;
/** How long the camera stays on after the scanner closes, so the next scan starts at once. */
export const CAMERA_KEEP_MS = 30_000;

let warm: MediaStream | null = null;
let releaseTimer: ReturnType<typeof setTimeout> | null = null;

/** The back camera, kept on for a short while between scans so reopening the scanner is instant. */
async function cameraStream(): Promise<MediaStream> {
  if (releaseTimer) clearTimeout(releaseTimer);
  releaseTimer = null;
  if (warm?.getVideoTracks().some((t) => t.readyState === 'live')) return warm;
  warm = await navigator.mediaDevices.getUserMedia({
    video: { facingMode: { ideal: 'environment' }, width: { ideal: 1280 }, height: { ideal: 720 } },
    audio: false,
  });
  // Ask for continuous focus where the camera offers it, so a close tag comes into focus quickly.
  const track = warm.getVideoTracks()[0];
  try {
    await track?.applyConstraints({
      advanced: [{ focusMode: 'continuous' } as MediaTrackConstraintSet],
    });
  } catch {
    // not every camera takes it
  }
  return warm;
}

function releaseCameraSoon(): void {
  if (releaseTimer) clearTimeout(releaseTimer);
  releaseTimer = setTimeout(() => {
    warm?.getTracks().forEach((t) => t.stop());
    warm = null;
    releaseTimer = null;
  }, CAMERA_KEEP_MS);
}

/** A short beep and buzz, so staff know the tag was read without looking. */
export function scanFeedback(): void {
  navigator.vibrate?.(80);
  try {
    const Ctx =
      window.AudioContext ??
      (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
    if (!Ctx) return;
    const ctx = new Ctx();
    const osc = ctx.createOscillator();
    const gain = ctx.createGain();
    osc.frequency.value = 1200;
    gain.gain.value = 0.15;
    osc.connect(gain).connect(ctx.destination);
    osc.start();
    osc.stop(ctx.currentTime + 0.09);
    osc.onended = () => void ctx.close();
  } catch {
    // sound is a nicety
  }
}

/**
 * Reads the QR code on a design tag with the phone's or tablet's camera. Uses the browser's own
 * barcode reader where there is one (Chrome on Android), otherwise ZXing on the middle of the frame.
 * The camera needs https. By default the scanner closes with the first code it reads; continuous
 * mode keeps going and ignores the same code read again within two seconds.
 */
@Component({
  selector: 'app-qr-scan-dialog',
  imports: [MatButtonModule, MatDialogModule],
  template: `
    <h2 mat-dialog-title>{{ data.title || 'Scan a tag' }}</h2>
    <mat-dialog-content class="col">
      <div class="frame" [class.hit]="hit()">
        <video #video playsinline muted aria-label="Camera"></video>
        <div class="aim" aria-hidden="true"></div>
      </div>
      @if (error()) {
        <div class="error-box" role="alert">{{ error() }}</div>
      } @else {
        <p class="muted">Hold the tag's QR code inside the square, about a hand's width away.</p>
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
      position: relative;
      width: min(420px, 80vw);
      aspect-ratio: 4 / 3;
      background: #000;
      border-radius: 8px;
      overflow: hidden;
      outline: 4px solid transparent;
      transition: outline-color 0.1s;
    }
    .frame.hit {
      outline-color: #2e7d32;
    }
    video {
      width: 100%;
      height: 100%;
      object-fit: cover;
    }
    .aim {
      position: absolute;
      inset: 0;
      margin: auto;
      width: 55%;
      aspect-ratio: 1;
      border: 3px solid rgba(255, 255, 255, 0.85);
      border-radius: 10px;
      box-shadow: 0 0 0 999px rgba(0, 0, 0, 0.25);
    }
    .frame.hit .aim {
      border-color: #66bb6a;
    }
  `,
})
export class QrScanDialogComponent implements AfterViewInit, OnDestroy {
  protected readonly data = inject<QrScanData>(MAT_DIALOG_DATA);
  private readonly ref = inject(MatDialogRef<QrScanDialogComponent, string>);
  private readonly video = viewChild.required<ElementRef<HTMLVideoElement>>('video');
  protected readonly error = signal('');
  protected readonly scanned = signal<string[]>([]);
  protected readonly hit = signal(false);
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
    try {
      const stream = await cameraStream();
      if (this.closed) return;
      const v = this.video().nativeElement;
      v.srcObject = stream;
      await v.play();
      const read = await this.reader(v);
      const tick = async () => {
        if (this.closed) return;
        const code = await read();
        if (code) this.found(code);
        if (!this.closed) this.timer = setTimeout(tick, SCAN_EVERY_MS);
      };
      void tick();
    } catch (e) {
      const name = (e as { name?: string })?.name;
      this.error.set(
        name === 'NotAllowedError'
          ? 'The camera was not allowed. Allow it for this site in the browser settings, then try again.'
          : 'The camera could not be started. Type the code instead.',
      );
    }
  }

  /** A function that reads one frame and gives the code in it, or "". */
  private async reader(v: HTMLVideoElement): Promise<() => Promise<string>> {
    const BD = (window as unknown as { BarcodeDetector?: new (o: object) => Detector })
      .BarcodeDetector;
    if (BD) {
      const detector = new BD({ formats: ['qr_code'] });
      return async () => {
        try {
          return (await detector.detect(v))[0]?.rawValue ?? '';
        } catch {
          return '';
        }
      };
    }
    // ZXing reads the middle square of the frame, scaled down: much faster than the whole frame.
    const { BrowserQRCodeReader } = await import('@zxing/browser');
    const zx = new BrowserQRCodeReader() as unknown as CanvasReader;
    const canvas = document.createElement('canvas');
    const ctx = canvas.getContext('2d', { willReadFrequently: true });
    return async () => {
      const w = v.videoWidth;
      const h = v.videoHeight;
      if (!ctx || !w || !h) return '';
      const side = Math.min(w, h) * 0.8;
      const out = Math.min(480, Math.round(side));
      canvas.width = out;
      canvas.height = out;
      ctx.drawImage(v, (w - side) / 2, (h - side) / 2, side, side, 0, 0, out, out);
      try {
        return zx.decodeFromCanvas(canvas).getText();
      } catch {
        return '';
      }
    };
  }

  private found(raw: string): void {
    const code = raw.trim();
    if (!code || this.closed) return;
    const now = Date.now();
    if (code === this.last && now - this.lastAt < 2000) return;
    this.last = code;
    this.lastAt = now;
    scanFeedback();
    this.hit.set(true);
    if (!this.data.continuous) {
      this.closed = true;
      // A moment of green so the read is seen, then close with the code.
      setTimeout(() => this.ref.close(code), 150);
      return;
    }
    setTimeout(() => this.hit.set(false), 300);
    this.scanned.update((s) => [...s, code]);
    this.data.onCode?.(code);
  }

  ngOnDestroy(): void {
    this.closed = true;
    if (this.timer) clearTimeout(this.timer);
    const v = this.video()?.nativeElement;
    if (v) v.srcObject = null;
    releaseCameraSoon();
  }
}
