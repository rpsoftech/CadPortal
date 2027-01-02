import { Graph } from './chatbot-api';
import {
  exits,
  isGraph,
  newExitId,
  newNode,
  pruneLinks,
  removeNode,
  renameExit,
  renameNode,
  setTarget,
  target,
} from './flow-model';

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

  it('takes the link of a removed choice with it, and the wrong-answer link of the last one', () => {
    let x = setTarget(setTarget(g(), 'a', 'more', 'b'), 'a', 'invalid', 'b');
    x = { ...x, nodes: x.nodes.map((n) => (n.id === 'a' ? { ...n, options: [] } : n)) };
    expect(pruneLinks(x, 'a', undefined).edges).toEqual([{ from: 'a', to: 'b' }]);
  });

  it('keeps the links of a check until the catalog is known', () => {
    const x: Graph = {
      start: 'c',
      nodes: [
        { id: 'c', type: 'check', call: 'known' },
        { id: 'b', type: 'end' },
      ],
      edges: [{ from: 'c', to: 'b', when: 'yes' }],
      settings: {},
    };
    expect(pruneLinks(x, 'c', undefined)).toBe(x);
    const cat = { fields: [], checks: [], actions: [] } as unknown as Parameters<typeof exits>[1];
    expect(pruneLinks(x, 'c', cat).edges.length).toBe(0);
  });

  it('renames a choice with its link, and refuses an id that is taken or not allowed', () => {
    const x = setTarget(g(), 'a', 'more', 'b');
    const y = renameExit(x, 'a', 'more', 'rings');
    expect(y.nodes[0].options?.[0].id).toBe('rings');
    expect(target(y, 'a', 'rings')).toBe('b');
    expect(target(y, 'a', 'more')).toBe('');
    expect(renameExit(x, 'a', 'more', 'two words')).toBe(x);
    expect(renameExit(x, 'a', 'more', 'more')).toBe(x);
    // The ways out for a wrong answer and no answer in time are not names for a choice.
    expect(renameExit(x, 'a', 'more', 'invalid')).toBe(x);
    expect(renameExit(x, 'a', 'more', 'timeout')).toBe(x);
    expect(newExitId([{ id: 'choice2' }], 'choice')).toBe('choice3');
  });

  it('knows a flow from other JSON', () => {
    expect(isGraph(g())).toBe(true);
    for (const x of [
      null,
      [],
      {},
      { ...g(), nodes: {} },
      { ...g(), nodes: [null] },
      { ...g(), nodes: [{ id: 'a', type: 'dance' }] },
      { ...g(), nodes: [{ id: 'a', type: 'question', options: 'x' }] },
      { ...g(), edges: undefined },
      { ...g(), edges: [1] },
      { ...g(), entries: {} },
      { ...g(), settings: [] },
      { ...g(), settings: { test_numbers: '91' } },
    ]) {
      expect(isGraph(x)).toBe(false);
    }
  });
});
