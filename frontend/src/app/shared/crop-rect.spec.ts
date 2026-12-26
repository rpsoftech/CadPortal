import { describe, expect, it } from 'vitest';
import { CARD_RATIO, MIN_SIDE, defaultRect, dragRect, toSource } from './crop-rect';

describe('visiting card crop frame', () => {
  it('starts card shaped in the middle', () => {
    const r = defaultRect(400, 300);
    expect(r.w / r.h).toBeCloseTo(CARD_RATIO);
    expect(r.x + r.w / 2).toBeCloseTo(200);
    expect(r.y + r.h / 2).toBeCloseTo(150);
  });

  it('fits a narrow picture by its height', () => {
    const r = defaultRect(400, 100);
    expect(r.h).toBeCloseTo(85);
    expect(r.w).toBeLessThanOrEqual(400);
  });

  it('moves inside the picture only', () => {
    const start = { x: 10, y: 10, w: 100, h: 50 };
    expect(dragRect(start, 'move', -50, -50, 400, 300)).toEqual({ x: 0, y: 0, w: 100, h: 50 });
    expect(dragRect(start, 'move', 1000, 1000, 400, 300)).toEqual({
      x: 300,
      y: 250,
      w: 100,
      h: 50,
    });
  });

  it('resizes from a corner, never past the edge or below the smallest size', () => {
    const start = { x: 100, y: 100, w: 100, h: 60 };
    expect(dragRect(start, 'se', 50, 20, 400, 300)).toEqual({ x: 100, y: 100, w: 150, h: 80 });
    expect(dragRect(start, 'nw', -500, -500, 400, 300)).toEqual({ x: 0, y: 0, w: 200, h: 160 });
    const tiny = dragRect(start, 'se', -1000, -1000, 400, 300);
    expect(tiny.w).toBe(MIN_SIDE);
    expect(tiny.h).toBe(MIN_SIDE);
  });

  it('maps the frame to the photo’s own pixels', () => {
    expect(toSource({ x: 10, y: 20, w: 100, h: 50 }, 400, 4000)).toEqual({
      x: 100,
      y: 200,
      w: 1000,
      h: 500,
    });
  });
});
