/**
 * The phone numbers typed in one field, apart by commas, lines or spaces. A number may itself be typed
 * with spaces (+91 98765 43210): only pieces long enough to be whole numbers are taken apart at a space.
 */
export function phoneNumbers(typed: string): string[] {
  return typed
    .split(/[,;\n]+/)
    .flatMap((part) => {
      const pieces = part
        .split(/\s+/)
        .map((p) => p.replace(/\D/g, ''))
        .filter(Boolean);
      return pieces.every((p) => p.length >= 10) ? pieces : [pieces.join('')];
    })
    .filter(Boolean);
}
