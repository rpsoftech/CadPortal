import { describe, expect, it } from 'vitest';
import { sizeText, uploadView } from './upload-view';

describe('upload view', () => {
  it('shows the percentage and sizes while sending', () => {
    expect(uploadView(512 * 1024, 2 * 1024 * 1024)).toEqual({
      busy: true,
      progress: 25,
      label: 'Uploading 25% (512 KB of 2.0 MB)',
      error: '',
    });
  });
  it('says Saving once every byte is sent and the server is storing it', () => {
    expect(uploadView(100, 100).label).toBe('Saving…');
  });
  it('moves without a figure while the size is unknown', () => {
    expect(uploadView(0, 0).progress).toBeNull();
  });
  it('writes sizes as people read them', () => {
    expect(sizeText(300)).toBe('1 KB');
    expect(sizeText(850 * 1024)).toBe('850 KB');
    expect(sizeText(2.4 * 1024 * 1024)).toBe('2.4 MB');
  });
});
