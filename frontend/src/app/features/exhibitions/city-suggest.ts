/** How many cities the city field offers at once. */
export const CITY_SUGGESTIONS = 8;

const key = (s: string) => s.trim().replace(/\s+/g, ' ').toLowerCase();

/**
 * The saved cities that fit what staff typed (Keyur, Dec 27: pick a city from earlier visitors rather
 * than typing it): those starting with it first, then those containing it, capitals ignored, in the
 * server's order (most used first). Nothing is offered once the typed text is a saved city already.
 */
export function citySuggestions(all: string[], typed: string, max = CITY_SUGGESTIONS): string[] {
  const q = key(typed);
  if (!q) return all.slice(0, max);
  if (all.some((c) => key(c) === q)) return [];
  const starts = all.filter((c) => key(c).startsWith(q));
  const inside = all.filter((c) => !key(c).startsWith(q) && key(c).includes(q));
  return [...starts, ...inside].slice(0, max);
}

/** A typed city in the saved spelling when it matches one but for capitals or spaces, so "surat" saves as "Surat". */
export function canonicalCity(all: string[], typed: string): string {
  const q = key(typed);
  return all.find((c) => key(c) === q) ?? typed.trim().replace(/\s+/g, ' ');
}
