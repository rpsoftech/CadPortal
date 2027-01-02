import { Graph } from './chatbot-api';
import {
  HEAD_H,
  NODE_W,
  PORT_H,
  canvasSize,
  inPoint,
  linkPath,
  nodePos,
  portPoint,
  snap,
} from './canvas-geometry';

describe('canvas geometry', () => {
  it('places steps without a position in a column', () => {
    expect(nodePos({ id: 'a', type: 'end' }, 2)).toEqual({ x: 40, y: 320 });
    expect(nodePos({ id: 'a', type: 'end', x: 300, y: 0 }, 2)).toEqual({ x: 300, y: 0 });
  });

  it('runs a link from an exit row to the next step', () => {
    const a = portPoint({ x: 10, y: 20 }, 1);
    expect(a).toEqual({ x: 10 + NODE_W, y: 20 + HEAD_H + PORT_H + PORT_H / 2 });
    expect(inPoint({ x: 400, y: 100 })).toEqual({ x: 400, y: 100 + HEAD_H / 2 });
    expect(linkPath({ x: 0, y: 0 }, { x: 200, y: 0 })).toBe('M 0 0 C 100 0, 100 0, 200 0');
  });

  it('grows the canvas with the steps and snaps drops to the grid', () => {
    const g: Graph = {
      start: 'a',
      nodes: [{ id: 'a', type: 'end', x: 1500, y: 900 }],
      edges: [],
      settings: {},
    };
    expect(canvasSize(g, { a: 80 })).toEqual({ w: 1500 + NODE_W + 400, h: 900 + 80 + 300 });
    // Never 0, 0: that is how a step without a place is saved.
    expect(snap(-12, 47)).toEqual({ x: 10, y: 50 });
    const corner = snap(0, 0);
    expect(nodePos({ id: 'a', type: 'end', ...corner }, 3)).toEqual(corner);
  });
});
