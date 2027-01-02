import { FlowNode, Graph } from './chatbot-api';

/** Sizes of a step's box on the canvas, in canvas pixels. */
export const NODE_W = 200;
export const HEAD_H = 52;
export const PORT_H = 24;
export const PAD = 40;

/** Where a step sits: its saved x and y, or a column of its own when it has none yet. */
export function nodePos(n: FlowNode, index: number): { x: number; y: number } {
  const placed = (n.x ?? 0) > 0 || (n.y ?? 0) > 0;
  return placed ? { x: n.x ?? 0, y: n.y ?? 0 } : { x: PAD, y: PAD + index * 140 };
}

export function nodeHeight(exits: number): number {
  return HEAD_H + Math.max(exits, 0) * PORT_H + 6;
}

/** The point a link leaves from: the right edge of the exit's row. */
export function portPoint(
  pos: { x: number; y: number },
  exitIndex: number,
): { x: number; y: number } {
  return { x: pos.x + NODE_W, y: pos.y + HEAD_H + exitIndex * PORT_H + PORT_H / 2 };
}

/** The point a link arrives at: the left edge of the step's heading. */
export function inPoint(pos: { x: number; y: number }): { x: number; y: number } {
  return { x: pos.x, y: pos.y + HEAD_H / 2 };
}

/** A curved link between two points, bending out to the right and back in from the left. */
export function linkPath(a: { x: number; y: number }, b: { x: number; y: number }): string {
  const bend = Math.max(60, Math.abs(b.x - a.x) / 2);
  return `M ${a.x} ${a.y} C ${a.x + bend} ${a.y}, ${b.x - bend} ${b.y}, ${b.x} ${b.y}`;
}

/** How big the canvas must be to hold every step, with room to drag further. */
export function canvasSize(g: Graph, heights: Record<string, number>): { w: number; h: number } {
  let w = 900;
  let h = 500;
  g.nodes.forEach((n, i) => {
    const p = nodePos(n, i);
    w = Math.max(w, p.x + NODE_W + 400);
    h = Math.max(h, p.y + (heights[n.id] ?? HEAD_H) + 300);
  });
  return { w, h };
}

/** A position kept on the canvas and on a 10 px grid, so steps line up; at least 10, as 0, 0 means no place. */
export function snap(x: number, y: number): { x: number; y: number } {
  return { x: Math.max(10, Math.round(x / 10) * 10), y: Math.max(10, Math.round(y / 10) * 10) };
}
