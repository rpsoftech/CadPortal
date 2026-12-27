import { Graph } from './chatbot-api';
import { exits, newNode, removeNode, renameNode, setTarget, target } from './flow-model';

const g = (): Graph => ({
  start: 'a',
  nodes: [
    { id: 'a', type: 'question', text: 'Name?', options: [{ id: 'more', label: 'More' }] },
    { id: 'b', type: 'end' },
  ],
  edges: [{ from: 'a', to: 'b' }],
  settings: {},
});

describe('flow model', () => {
  it('lists a question’s ways out', () => {
    expect(exits(g().nodes[0], undefined)).toEqual(['', 'more', 'invalid']);
    expect(exits(g().nodes[1], undefined)).toEqual([]);
  });

  it('points an exit at a step and takes it away again', () => {
    let x = setTarget(g(), 'a', 'more', 'b');
    expect(target(x, 'a', 'more')).toBe('b');
    expect(target(x, 'a', '')).toBe('b');
    x = setTarget(x, 'a', '', '');
    expect(target(x, 'a', '')).toBe('');
    expect(x.edges.length).toBe(1);
  });

  it('adds, renames and removes steps with their links', () => {
    const n = newNode(g(), 'question');
    expect(n.id).toBe('question1');
    let x = renameNode(g(), 'a', 'ask');
    expect(x.start).toBe('ask');
    expect(x.edges[0].from).toBe('ask');
    expect(renameNode(x, 'ask', 'b')).toBe(x);
    x = removeNode(x, 'ask');
    expect(x.start).toBe('b');
    expect(x.edges.length).toBe(0);
  });
});
