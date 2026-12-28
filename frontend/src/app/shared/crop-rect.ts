/** A crop frame on the shown picture, in screen pixels. */
export interface Rect {
  x: number;
  y: number;
  w: number;
  h: number;
}

/** Which part of the frame a finger holds: the middle moves it, a corner resizes it. */
export type Grip = 'move' | 'nw' | 'ne' | 'sw' | 'se';

/** Business card shape (85 x 49 mm, about 1.75 : 1). */
export const CARD_RATIO = 1.75;
/** The smallest frame, so a corner stays easy to hold. */
export const MIN_SIDE = 40;

/** The frame a picture starts with: card shaped, in the middle, 85% of the width (or less to fit the height). */
export function defaultRect(viewW: number, viewH: number, ratio = CARD_RATIO): Rect {
  let w = viewW * 0.85;
  let h = w / ratio;
  if (h > viewH * 0.85) {
    h = viewH * 0.85;
    w = h * ratio;
  }
  return { x: (viewW - w) / 2, y: (viewH - h) / 2, w, h };
}

/** The frame moved or resized by a drag of (dx, dy), kept inside the picture and not smaller than MIN_SIDE. */
export function dragRect(
  start: Rect,
  grip: Grip,
  dx: number,
  dy: number,
  viewW: number,
  viewH: number,
): Rect {
  if (grip === 'move') {
    return {
      ...start,
      x: Math.min(Math.max(0, start.x + dx), viewW - start.w),
      y: Math.min(Math.max(0, start.y + dy), viewH - start.h),
    };
  }
  let left = start.x;
  let top = start.y;
  let right = start.x + start.w;
  let bottom = start.y + start.h;
  if (grip === 'nw' || grip === 'sw') left = Math.min(Math.max(0, left + dx), right - MIN_SIDE);
  if (grip === 'ne' || grip === 'se')
    right = Math.max(Math.min(viewW, right + dx), left + MIN_SIDE);
  if (grip === 'nw' || grip === 'ne') top = Math.min(Math.max(0, top + dy), bottom - MIN_SIDE);
  if (grip === 'sw' || grip === 'se')
    bottom = Math.max(Math.min(viewH, bottom + dy), top + MIN_SIDE);
  return { x: left, y: top, w: right - left, h: bottom - top };
}

/** The frame in the picture's own pixels, for a picture shown at `shownW` wide that is `naturalW` wide. */
export function toSource(r: Rect, shownW: number, naturalW: number): Rect {
  const k = naturalW / shownW;
  return {
    x: Math.round(r.x * k),
    y: Math.round(r.y * k),
    w: Math.max(1, Math.round(r.w * k)),
    h: Math.max(1, Math.round(r.h * k)),
  };
}
