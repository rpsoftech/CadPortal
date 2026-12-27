import { Catalog, FlowEdge, FlowNode, Graph, NodeType } from './chatbot-api';

/** Plain words for each kind of step, for the editor. */
export const NODE_LABELS: Record<NodeType, string> = {
  message: 'Send a message',
  question: 'Ask a question',
  condition: 'If / else',
  check: 'Check in the portal',
  action: 'Do in the portal',
  api: 'Fetch from a web API',
  media: 'Send pictures',
  set: 'Set a variable',
  handoff: 'Hand to a person',
  end: 'End the chat',
};

export const NODE_TYPES = Object.keys(NODE_LABELS) as NodeType[];

/** The ways out of a step that the editor offers, as edge conditions ('' is the default). */
export function exits(n: FlowNode, cat: Catalog | undefined): string[] {
  switch (n.type) {
    case 'end':
      return [];
    case 'handoff':
      return [];
    case 'question': {
      const out = [''];
      for (const o of n.options ?? []) out.push(o.id);
      if (n.validate || (n.options ?? []).length) out.push('invalid');
      if (n.timeout_seconds) out.push('timeout');
      return out;
    }
    case 'condition':
      return [...(n.rules ?? []).map((r) => r.id), ''];
    case 'check':
      return [...(cat?.checks.find((c) => c.key === n.call)?.outcomes ?? []), ''];
    case 'action':
      return [...(cat?.actions.find((c) => c.key === n.call)?.outcomes ?? []), ''];
    case 'api':
      return ['ok', 'error'];
    case 'media':
      return ['', 'empty'];
    default:
      return [''];
  }
}

/** The label of an exit: next for the default, else its condition. */
export function exitLabel(n: FlowNode, when: string): string {
  if (when === '') {
    if (n.type === 'condition') return 'else';
    if (n.type === 'check' || n.type === 'action') return 'otherwise';
    return 'next';
  }
  const opt = (n.options ?? []).find((o) => o.id === when);
  if (opt) return `choice: ${opt.label}`;
  return when;
}

/** Where an exit leads, or ''. */
export function target(g: Graph, from: string, when: string): string {
  return g.edges.find((e) => e.from === from && (e.when ?? '') === when)?.to ?? '';
}

/** The graph with one exit pointed at another step ('' removes the link). */
export function setTarget(g: Graph, from: string, when: string, to: string): Graph {
  const edges: FlowEdge[] = g.edges.filter((e) => !(e.from === from && (e.when ?? '') === when));
  if (to) edges.push(when ? { from, to, when } : { from, to });
  return { ...g, edges };
}

/** A new id not used yet, like question2. */
export function newId(g: Graph, type: NodeType): string {
  for (let i = 1; ; i++) {
    const id = `${type}${i}`;
    if (!g.nodes.some((n) => n.id === id)) return id;
  }
}

/** A new step of a kind, with what it needs to be saved. */
export function newNode(g: Graph, type: NodeType): FlowNode {
  const id = newId(g, type);
  const n: FlowNode = { id, type, x: 40, y: 40 + 120 * g.nodes.length };
  switch (type) {
    case 'message':
    case 'question':
      n.text = '';
      break;
    case 'condition':
      n.rules = [{ id: 'yes', var: 'text', op: 'contains', value: '' }];
      break;
    case 'api':
      n.api = { method: 'GET', url: 'https://', map: [{ var: 'items', path: '' }] };
      break;
    case 'media':
      n.media = { list: 'var.items' };
      break;
    case 'set':
      n.set_var = 'page';
      n.value = '1';
      break;
  }
  return n;
}

/** The graph without a step and its links; the first step moves on if it was the one removed. */
export function removeNode(g: Graph, id: string): Graph {
  const nodes = g.nodes.filter((n) => n.id !== id);
  return {
    ...g,
    nodes,
    edges: g.edges.filter((e) => e.from !== id && e.to !== id),
    entries: (g.entries ?? []).filter((e) => e.node !== id),
    start: g.start === id ? (nodes[0]?.id ?? '') : g.start,
  };
}

/** The graph with a step renamed everywhere it is used. */
export function renameNode(g: Graph, from: string, to: string): Graph {
  if (from === to || g.nodes.some((n) => n.id === to)) return g;
  return {
    ...g,
    start: g.start === from ? to : g.start,
    nodes: g.nodes.map((n) => (n.id === from ? { ...n, id: to } : n)),
    edges: g.edges.map((e) => ({
      ...e,
      from: e.from === from ? to : e.from,
      to: e.to === from ? to : e.to,
    })),
    entries: (g.entries ?? []).map((e) => (e.node === from ? { ...e, node: to } : e)),
  };
}
