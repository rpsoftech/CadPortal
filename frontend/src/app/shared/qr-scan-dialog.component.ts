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

/**
 * Whether the page itself may use the camera (the server's Permissions-Policy header), where the browser can
 * say; null where it cannot (Safari, Firefox).
 */
export function pageMayUseCamera(): boolean | null {
  const policy = (document as { permissionsPolicy?: { allowsFeature?: (f: string) => boolean } })
    .permissionsPolicy;
  return typeof policy?.allowsFeature === 'function' ? policy.allowsFeature('camera') : null;
}

/** What to tell staff when the camera does not start, with the browser's own reason name for support. */
export function cameraErrorText(e: unknown, pageAllowed: boolean | null): string {
  const name = (e as { name?: string } | null)?.name || 'Error';
  if (pageAllowed === false)
    return `This portal page is not allowed to use the camera (set on the server, not on the phone). Type the code instead. (${name})`;
  switch (name) {
    case 'NotAllowedError':
    case 'SecurityError':
      return `The camera was not allowed. Allow it for this site in the browser settings, then try again. (${name})`;
    case 'NotFoundError':
    case 'OverconstrainedError':
      return `No camera was found that could be used. Type the code instead. (${name})`;
    case 'NotReadableError':
    case 'AbortError':
      return `The camera is busy or could not be started. Close other apps using it, then try again. (${name})`;
    default:
      return `The camera could not be started. Type the code instead. (${name})`;
  }
}

/** The aiming square's side, as a share of the camera frame's height; the scanner reads only that square. */
export const AIM_SHARE = 0.8;

/**
 * The part of a camera picture the scanner reads: the square drawn on screen. The 4:3 frame shows the
 * middle of the picture (object-fit: cover), and the square is AIM_SHARE of the frame's height, in
 * the middle, so a QR code outside it (another tag in view) is never read. Sizes are in the picture's
 * own pixels.
 */
export function readSquare(vw: number, vh: number): { sx: number; sy: number; side: number } {
  const frame = 4 / 3;
  const visH = vw / vh > frame ? vh : vw / frame; // the height of the part of the picture on screen
  const side = visH * AIM_SHARE;
  return { sx: (vw - side) / 2, sy: (vh - side) / 2, side };
}

/** How often a frame is read, in ms: fast enough to feel instant, light enough for a phone. */
export const SCAN_EVERY_MS = 60;

/** The back camera, asking for a sharp picture and continuous focus where the camera offers them. */
async function cameraStream(): Promise<MediaStream> {
  const stream = await openCamera(navigator.mediaDevices);
  try {
    await stream
      .getVideoTracks()[0]
      ?.applyConstraints({ advanced: [{ focusMode: 'continuous' } as MediaTrackConstraintSet] });
  } catch {
    // not every camera takes it
  }
  return stream;
}

/**
 * Opens the back camera at a sharp size; a camera that cannot give that (some Android phones) is opened again
 * asking only for the back camera. A refusal (not allowed) is not retried.
 */
export async function openCamera(
  devices: Pick<MediaDevices, 'getUserMedia'>,
): Promise<MediaStream> {
  try {
    return await devices.getUserMedia({
      video: {
        facingMode: { ideal: 'environment' },
        width: { ideal: 1280 },
        height: { ideal: 720 },
      },
      audio: false,
    });
  } catch (e) {
    const name = (e as { name?: string } | null)?.name;
    if (name !== 'OverconstrainedError' && name !== 'NotReadableError' && name !== 'AbortError')
      throw e;
    return devices.getUserMedia({ video: { facingMode: { ideal: 'environment' } }, audio: false });
  }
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
 * barcode reader where there is one (Chrome on Android), otherwise ZXing, and reads only the white
 * square in the middle.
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
        <p class="hint">
          Hold one tag's QR code inside the white square in the middle. Only the square is read.
        </p>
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
      /* the same square the scanner reads: AIM_SHARE of the frame's height */
      height: 80%;
      aspect-ratio: 1;
      border: 3px solid rgba(255, 255, 255, 0.85);
      border-radius: 10px;
      box-shadow: 0 0 0 999px rgba(0, 0, 0, 0.25);
    }
    .hint {
      font-weight: 500;
      margin: 0;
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
  private stream: MediaStream | null = null;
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
      this.stream = await cameraStream();
      if (this.closed) {
        this.stopCamera();
        return;
      }
      const v = this.video().nativeElement;
      v.srcObject = this.stream;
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
      this.error.set(cameraErrorText(e, pageMayUseCamera()));
    }
  }

  /** A function that reads the aiming square of one frame and gives the code in it, or "". */
  private async reader(v: HTMLVideoElement): Promise<() => Promise<string>> {
    const canvas = document.createElement('canvas');
    const ctx = canvas.getContext('2d', { willReadFrequently: true });
    // Copies only the square on screen into the canvas, scaled down: a QR code elsewhere in view is
    // not read, and a small picture reads faster.
    const grab = (): boolean => {
      const w = v.videoWidth;
      const h = v.videoHeight;
      if (!ctx || !w || !h) return false;
      const { sx, sy, side } = readSquare(w, h);
      const out = Math.min(480, Math.round(side));
      canvas.width = out;
      canvas.height = out;
      ctx.drawImage(v, sx, sy, side, side, 0, 0, out, out);
      return true;
    };
    const BD = (window as unknown as { BarcodeDetector?: new (o: object) => Detector })
      .BarcodeDetector;
    if (BD) {
      const detector = new BD({ formats: ['qr_code'] });
      return async () => {
        if (!grab()) return '';
        try {
          return (await detector.detect(canvas))[0]?.rawValue ?? '';
        } catch {
          return '';
        }
      };
    }
    const { BrowserQRCodeReader } = await import('@zxing/browser');
    const zx = new BrowserQRCodeReader() as unknown as CanvasReader;
    return async () => {
      if (!grab()) return '';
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
      // One tag per scan: stop reading and turn the camera off, show green for a moment, then close.
      this.closed = true;
      if (this.timer) clearTimeout(this.timer);
      this.stopCamera();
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
    this.stopCamera();
  }

  private stopCamera(): void {
    this.stream?.getTracks().forEach((t) => t.stop());
    this.stream = null;
    const v = this.video()?.nativeElement;
    if (v) v.srcObject = null;
  }
}
