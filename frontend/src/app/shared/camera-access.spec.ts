import { describe, expect, it, vi } from 'vitest';
import headers from '../../../nginx/security-headers.conf' with { loader: 'text' };
import { cameraErrorText, openCamera } from './qr-scan-dialog.component';

const err = (name: string) => Object.assign(new Error(name), { name });

describe('camera access', () => {
  it('lets the portal pages use the camera (Chrome and Android refuse it under camera=())', () => {
    const line = headers.split('\n').find((l) => l.startsWith('add_header Permissions-Policy'));
    expect(line).toContain('camera=(self)');
    expect(line).not.toContain('camera=()');
    expect(line).toContain('microphone=()');
  });

  it('says when the page itself may not use the camera, and names the reason', () => {
    expect(cameraErrorText(err('NotAllowedError'), false)).toContain('set on the server');
    expect(cameraErrorText(err('NotAllowedError'), true)).toContain('browser settings');
    expect(cameraErrorText(err('NotAllowedError'), null)).toContain('(NotAllowedError)');
    expect(cameraErrorText(err('NotReadableError'), true)).toContain('busy');
    expect(cameraErrorText(err('NotFoundError'), null)).toContain('No camera');
    expect(cameraErrorText(null, null)).toContain('(Error)');
  });

  it('opens the camera again with fewer wishes when a phone cannot meet them', async () => {
    const stream = {} as MediaStream;
    const getUserMedia = vi
      .fn()
      .mockRejectedValueOnce(err('OverconstrainedError'))
      .mockResolvedValueOnce(stream);
    await expect(openCamera({ getUserMedia })).resolves.toBe(stream);
    expect(getUserMedia).toHaveBeenCalledTimes(2);
    expect(getUserMedia.mock.calls[1][0]).toEqual({
      video: { facingMode: { ideal: 'environment' } },
      audio: false,
    });
  });

  it('does not ask again after a refusal', async () => {
    const getUserMedia = vi.fn().mockRejectedValue(err('NotAllowedError'));
    await expect(openCamera({ getUserMedia })).rejects.toMatchObject({ name: 'NotAllowedError' });
    expect(getUserMedia).toHaveBeenCalledTimes(1);
  });
});
