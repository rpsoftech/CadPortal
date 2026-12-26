import { describe, expect, it } from 'vitest';
import { SHRINK_MIN_BYTES, shouldShrink, shrinkImage, shrunkSize } from './image-shrink';

describe('image shrinking before upload', () => {
  it('shrinks only large photos', () => {
    expect(shouldShrink('image/jpeg', 5_000_000)).toBe(true);
    expect(shouldShrink('image/png', SHRINK_MIN_BYTES + 1)).toBe(true);
    expect(shouldShrink('image/jpeg', 200_000)).toBe(false);
    expect(shouldShrink('image/gif', 5_000_000)).toBe(false);
    expect(shouldShrink('video/mp4', 50_000_000)).toBe(false);
    expect(shouldShrink('text/vcard', 5_000_000)).toBe(false);
  });

  it('keeps the shape and brings the long side to 1600', () => {
    expect(shrunkSize(4000, 3000)).toEqual({ w: 1600, h: 1200 });
    expect(shrunkSize(3000, 4000)).toEqual({ w: 1200, h: 1600 });
    expect(shrunkSize(1200, 900)).toEqual({ w: 1200, h: 900 });
  });

  it('returns a file it cannot or need not shrink unchanged', async () => {
    const small = new File(['x'], 'card.jpg', { type: 'image/jpeg' });
    expect(await shrinkImage(small)).toBe(small);
    const video = new File([new Uint8Array(SHRINK_MIN_BYTES + 10)], 'clip.mp4', {
      type: 'video/mp4',
    });
    expect(await shrinkImage(video)).toBe(video);
  });
});
