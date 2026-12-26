import { describe, expect, it } from 'vitest';
import { AIM_SHARE, readSquare } from './qr-scan-dialog.component';

describe('readSquare', () => {
  it('reads the square drawn on screen from a wide camera picture', () => {
    // 1280x720 fills the 4:3 frame by height: the square is 80% of 720.
    const r = readSquare(1280, 720);
    expect(r.side).toBeCloseTo(720 * AIM_SHARE);
    expect(r.sx).toBeCloseTo((1280 - r.side) / 2);
    expect(r.sy).toBeCloseTo((720 - r.side) / 2);
  });
  it('reads the same square from an upright phone picture', () => {
    // 720x1280 fills the 4:3 frame by width: the frame shows 540 of its height.
    const r = readSquare(720, 1280);
    expect(r.side).toBeCloseTo(540 * AIM_SHARE);
    expect(r.sy).toBeCloseTo((1280 - r.side) / 2);
  });
  it('stays inside the picture', () => {
    for (const [w, h] of [
      [640, 480],
      [1920, 1080],
      [480, 640],
    ]) {
      const r = readSquare(w, h);
      expect(r.sx).toBeGreaterThanOrEqual(0);
      expect(r.sy).toBeGreaterThanOrEqual(0);
      expect(r.sx + r.side).toBeLessThanOrEqual(w);
      expect(r.sy + r.side).toBeLessThanOrEqual(h);
    }
  });
});
