/** The longest side a photo is sent at: sharp enough to read a visiting card, small on slow stall internet. */
export const SHRINK_MAX_EDGE = 1600;
/** Pictures this small (bytes) are sent as they are. */
export const SHRINK_MIN_BYTES = 400 * 1024;

/** Whether a picture is worth shrinking before upload: a large photo, not a GIF, SVG or other file. */
export function shouldShrink(type: string, bytes: number): boolean {
  return /^image\/(jpeg|png|webp|heic|heif)$/i.test(type) && bytes > SHRINK_MIN_BYTES;
}

/** The size to draw a picture at so its longest side is at most maxEdge, keeping its shape. */
export function shrunkSize(
  w: number,
  h: number,
  maxEdge = SHRINK_MAX_EDGE,
): { w: number; h: number } {
  const long = Math.max(w, h);
  if (long <= maxEdge || long <= 0) return { w, h };
  const k = maxEdge / long;
  return { w: Math.max(1, Math.round(w * k)), h: Math.max(1, Math.round(h * k)) };
}

/**
 * A large phone photo redrawn as a JPEG with its longest side at most SHRINK_MAX_EDGE, the right way up.
 * Anything else, a browser that cannot redraw it, or a result that is not smaller comes back unchanged, so an
 * upload never fails because of this step. With always, any picture the browser can draw (an iPhone's HEIC
 * too) comes back as a JPEG, whatever its size.
 */
export async function shrinkImage(
  file: File,
  maxEdge = SHRINK_MAX_EDGE,
  always = false,
): Promise<File> {
  const worth = always
    ? /^image\//i.test(file.type) || file.type === ''
    : shouldShrink(file.type, file.size);
  if (!worth || typeof createImageBitmap !== 'function') return file;
  try {
    const bmp = await createImageBitmap(file, { imageOrientation: 'from-image' });
    const { w, h } = shrunkSize(bmp.width, bmp.height, maxEdge);
    const canvas = document.createElement('canvas');
    canvas.width = w;
    canvas.height = h;
    const ctx = canvas.getContext('2d');
    if (!ctx) return file;
    ctx.drawImage(bmp, 0, 0, w, h);
    bmp.close?.();
    const blob = await new Promise<Blob | null>((ok) => canvas.toBlob(ok, 'image/jpeg', 0.85));
    if (!blob || (!always && blob.size >= file.size)) return file;
    const name = file.name.replace(/\.[^.]+$/, '') + '.jpg';
    return new File([blob], name, { type: 'image/jpeg', lastModified: file.lastModified });
  } catch {
    return file;
  }
}
