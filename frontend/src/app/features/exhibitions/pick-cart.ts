import { PickDesign } from '../../core/exhibitions-api';

/** One design in the visitor's cart. */
export interface CartItem {
  pieces: number;
  purity: string;
}

/** The cart as order lines, in the order the designs are listed; designs at 0 pieces are left out. */
export function cartLines(
  designs: PickDesign[],
  cart: Record<string, CartItem>,
): { design_code: string; pieces: number; purity: string }[] {
  return designs
    .filter((d) => (cart[d.code]?.pieces ?? 0) > 0)
    .map((d) => ({
      design_code: d.code,
      pieces: Math.min(100000, Math.floor(cart[d.code].pieces)),
      purity: d.locked_alloy || cart[d.code].purity,
    }));
}

/** Designs grouped by category, keeping the list's order. */
export function byCategory(designs: PickDesign[]): { category: string; designs: PickDesign[] }[] {
  const out: { category: string; designs: PickDesign[] }[] = [];
  for (const d of designs) {
    let g = out.find((x) => x.category === d.category);
    if (!g) out.push((g = { category: d.category, designs: [] }));
    g.designs.push(d);
  }
  return out;
}

/** Designs whose code or name holds the search words. */
export function searchDesigns(designs: PickDesign[], q: string): PickDesign[] {
  const words = q.toLowerCase().split(/\s+/).filter(Boolean);
  if (!words.length) return designs;
  return designs.filter((d) => {
    const hay = `${d.code} ${d.name} ${d.category}`.toLowerCase();
    return words.every((w) => hay.includes(w));
  });
}
