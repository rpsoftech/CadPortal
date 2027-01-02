import { Component, ElementRef, computed, input, output, signal, viewChild } from '@angular/core';
import { Catalog, FlowNode, Graph, StepCount } from './chatbot-api';
import {
  HEAD_H,
  NODE_W,
  PORT_H,
  canvasSize,
  inPoint,
  linkPath,
  nodeHeight,
  nodePos,
  portPoint,
  snap,
} from './canvas-geometry';
import { NODE_LABELS, exitLabel, exits, target } from './flow-model';

interface Box {
  node: FlowNode;
  x: number;
  y: number;
  h: number;
  exits: { when: string; label: string; to: string }[];
}

/**
 * The flow drawn as boxes and links. Drag a box by its heading to move it; drag from a way out's dot
 * to a box to link them; click a box to edit it beside the canvas. With the keyboard: Tab to a box,
 * Enter to pick it, arrow keys to move it. Counts show how many chats reached each step
 * and grow while chats run.
 */
@Component({
  selector: 'app-flow-canvas',
  template: `
    <div class="wrap" #wrap>
      <svg
        class="canvas"
        [attr.width]="size().w"
        [attr.height]="size().h"
        (pointermove)="move($event)"
        (pointerup)="drop($event)"
        (pointerleave)="cancel()"
        (pointercancel)="cancel()"
        role="group"
        aria-label="Flow canvas"
      >
        <defs>
          <marker
            id="arrow"
            viewBox="0 0 10 10"
            refX="9"
            refY="5"
            markerWidth="7"
            markerHeight="7"
            orient="auto-start-reverse"
          >
            <path d="M 0 0 L 10 5 L 0 10 z" class="arrowhead" />
          </marker>
          <!-- A long id or label ends inside its box. -->
          <clipPath id="box-text">
            <rect [attr.width]="nodeW - 14" height="2000" />
          </clipPath>
        </defs>
        @for (l of links(); track l.key) {
          <path [attr.d]="l.d" class="link" [class.hot]="l.hot" marker-end="url(#arrow)" />
          @if (l.count) {
            <text [attr.x]="l.mx" [attr.y]="l.my - 4" class="count">{{ l.count }}</text>
          }
        }
        @if (wire(); as w) {
          <path [attr.d]="w.d" class="link wire" />
        }
        @for (b of boxes(); track b.node.id) {
          <g
            [attr.transform]="'translate(' + b.x + ',' + b.y + ')'"
            [attr.data-node]="b.node.id"
            class="box"
            [class.selected]="selected() === b.node.id"
            [class.start]="graph().start === b.node.id"
            tabindex="0"
            role="button"
            [attr.aria-label]="boxLabel(b)"
            [attr.aria-pressed]="selected() === b.node.id"
            (keydown)="key($event, b)"
          >
            <rect
              [attr.width]="nodeW"
              [attr.height]="b.h"
              rx="10"
              class="body"
              [attr.data-node]="b.node.id"
            />
            <rect
              [attr.width]="nodeW"
              [attr.height]="headH"
              rx="10"
              class="head"
              [attr.data-node]="b.node.id"
              (pointerdown)="grab($event, b)"
              (click)="pick(b.node.id)"
            />
            <text
              x="10"
              y="20"
              class="title"
              clip-path="url(#box-text)"
              [attr.data-node]="b.node.id"
            >
              {{ b.node.id }}
            </text>
            <text x="10" y="40" class="kind" [attr.data-node]="b.node.id">
              {{ labels[b.node.type] }}
            </text>
            @if (reached(b.node.id); as r) {
              <text [attr.x]="nodeW - 10" y="20" class="reached" text-anchor="end">{{ r }}</text>
            }
            @for (e of b.exits; track e.when; let i = $index) {
              <text
                x="12"
                [attr.y]="headH + i * portH + 16"
                class="exit"
                clip-path="url(#box-text)"
                [attr.data-node]="b.node.id"
              >
                {{ e.label }}
              </text>
              <circle
                [attr.cx]="nodeW"
                [attr.cy]="headH + i * portH + portH / 2"
                r="7"
                class="port"
                [class.linked]="!!e.to"
                (pointerdown)="startWire($event, b, i, e.when)"
              >
                <title>Drag to a step to link "{{ e.label }}"</title>
              </circle>
            }
          </g>
        }
      </svg>
    </div>
  `,
  styles: `
    .wrap {
      overflow: auto;
      max-height: 70vh;
      border: 1px solid var(--mat-sys-outline-variant);
      border-radius: 12px;
      background: var(--mat-sys-surface-container-lowest, var(--mat-sys-surface));
    }
    /* Only a heading and a dot take the finger, so the canvas still scrolls on a phone. */
    .head,
    .port {
      touch-action: none;
    }
    .canvas {
      display: block;
      user-select: none;
    }
    .link {
      fill: none;
      stroke: var(--mat-sys-outline);
      stroke-width: 2;
    }
    .link.hot {
      stroke: var(--mat-sys-primary);
      stroke-width: 3;
    }
    .wire {
      stroke-dasharray: 6 4;
      stroke: var(--mat-sys-primary);
    }
    .arrowhead {
      fill: var(--mat-sys-outline);
    }
    .box .body {
      fill: var(--mat-sys-surface);
      stroke: var(--mat-sys-outline-variant);
    }
    .box .head {
      fill: var(--mat-sys-surface-container);
      cursor: grab;
    }
    .box.start .body {
      stroke: var(--mat-sys-primary);
      stroke-width: 2;
    }
    .box.selected .body {
      stroke: var(--mat-sys-tertiary, #b45309);
      stroke-width: 3;
    }
    .box:focus-visible {
      outline: none;
    }
    .box:focus-visible .body {
      stroke: var(--mat-sys-primary);
      stroke-width: 3;
      stroke-dasharray: 4 3;
    }
    .title {
      font: 600 13px var(--mat-sys-body-medium-font, sans-serif);
      fill: var(--mat-sys-on-surface);
    }
    .kind,
    .exit {
      font: 12px var(--mat-sys-body-small-font, sans-serif);
      fill: var(--mat-sys-on-surface-variant);
    }
    .reached,
    .count {
      font: 600 12px sans-serif;
      fill: var(--mat-sys-primary);
    }
    .port {
      fill: var(--mat-sys-surface);
      stroke: var(--mat-sys-primary);
      stroke-width: 2;
      cursor: crosshair;
    }
    .port.linked {
      fill: var(--mat-sys-primary);
    }
  `,
})
export class FlowCanvasComponent {
  readonly graph = input.required<Graph>();
  readonly catalog = input<Catalog | undefined>();
  readonly counts = input<Map<string, StepCount>>(new Map());
  readonly selected = input('');
  /** A step was dragged to x, y. */
  readonly moved = output<{ id: string; x: number; y: number }>();
  /** A step was clicked, or picked with Enter. */
  readonly picked = output<string>();
  /** A way out was dragged to a step. */
  readonly linked = output<{ from: string; when: string; to: string }>();

  protected readonly labels = NODE_LABELS;
  protected readonly nodeW = NODE_W;
  protected readonly headH = HEAD_H;
  protected readonly portH = PORT_H;
  private readonly wrap = viewChild.required<ElementRef<HTMLElement>>('wrap');
  /** The step being dragged and where the pointer grabbed it. */
  private readonly dragging = signal<{
    id: string;
    dx: number;
    dy: number;
    x: number;
    y: number;
    x0: number;
    y0: number;
  } | null>(null);
  /** A link being drawn from a way out. */
  protected readonly wire = signal<{ from: string; when: string; d: string } | null>(null);
  private wireStart: { x: number; y: number } | null = null;

  protected readonly boxes = computed<Box[]>(() => {
    const g = this.graph();
    const drag = this.dragging();
    return g.nodes.map((node, i) => {
      const ways = exits(node, this.catalog());
      const pos = drag?.id === node.id ? { x: drag.x, y: drag.y } : nodePos(node, i);
      return {
        node,
        x: pos.x,
        y: pos.y,
        h: nodeHeight(ways.length),
        exits: ways.map((w) => ({ when: w, label: exitLabel(node, w), to: target(g, node.id, w) })),
      };
    });
  });

  protected readonly size = computed(() => {
    const heights: Record<string, number> = {};
    for (const b of this.boxes()) heights[b.node.id] = b.h;
    const g = this.graph();
    return canvasSize(
      { ...g, nodes: this.boxes().map((b) => ({ ...b.node, x: b.x, y: b.y })) },
      heights,
    );
  });

  protected readonly links = computed(() => {
    const at = new Map(this.boxes().map((b) => [b.node.id, b]));
    const out: { key: string; d: string; hot: boolean; count: number; mx: number; my: number }[] =
      [];
    for (const b of this.boxes()) {
      const branches = this.counts().get(b.node.id)?.branches ?? {};
      b.exits.forEach((e, i) => {
        const to = e.to ? at.get(e.to) : undefined;
        if (!to) return;
        const a = portPoint(b, i);
        const z = inPoint(to);
        const count = branches[e.when || 'next'] ?? branches[e.when] ?? 0;
        out.push({
          key: `${b.node.id}|${e.when}`,
          d: linkPath(a, z),
          hot: count > 0,
          count,
          mx: (a.x + z.x) / 2,
          my: (a.y + z.y) / 2,
        });
      });
    }
    return out;
  });

  /** What a box says to a screen reader: all the text it shows, in its order, so voice control finds it. */
  protected boxLabel(b: Box): string {
    const words = [
      b.node.id,
      this.labels[b.node.type],
      this.reached(b.node.id) || '',
      ...b.exits.map((e) => e.label),
    ].filter(Boolean);
    return words.join(' ') + (this.graph().start === b.node.id ? ', first step' : '');
  }

  protected reached(id: string): number {
    return this.counts().get(id)?.reached ?? 0;
  }

  private point(ev: PointerEvent): { x: number; y: number } {
    const r = (ev.currentTarget as Element).closest('svg')!.getBoundingClientRect();
    return { x: ev.clientX - r.left, y: ev.clientY - r.top };
  }

  protected grab(ev: PointerEvent, b: Box): void {
    if (ev.button !== 0) return; // the right button's menu would swallow the end of the drag
    const p = this.point(ev);
    (ev.target as Element).setPointerCapture?.(ev.pointerId);
    this.dragging.set({
      id: b.node.id,
      dx: p.x - b.x,
      dy: p.y - b.y,
      x: b.x,
      y: b.y,
      x0: b.x,
      y0: b.y,
    });
  }

  protected startWire(ev: PointerEvent, b: Box, i: number, when: string): void {
    ev.stopPropagation();
    if (ev.button !== 0) return;
    this.wireStart = portPoint(b, i);
    this.wire.set({ from: b.node.id, when, d: linkPath(this.wireStart, this.wireStart) });
  }

  protected move(ev: PointerEvent): void {
    const d = this.dragging();
    const w = this.wire();
    if (!d && !w) return;
    const svg = this.wrap().nativeElement.querySelector('svg')!;
    const r = svg.getBoundingClientRect();
    const p = { x: ev.clientX - r.left, y: ev.clientY - r.top };
    if (d) this.dragging.set({ ...d, x: p.x - d.dx, y: p.y - d.dy });
    if (w && this.wireStart) this.wire.set({ ...w, d: linkPath(this.wireStart, p) });
  }

  protected drop(ev: PointerEvent): void {
    this.endDrag();
    const w = this.wire();
    if (w) {
      this.wire.set(null);
      this.wireStart = null;
      const el = document.elementFromPoint(ev.clientX, ev.clientY);
      const to = el?.closest('[data-node]')?.getAttribute('data-node');
      if (to) this.linked.emit({ from: w.from, when: w.when, to });
    }
  }

  protected cancel(): void {
    this.wire.set(null);
    this.wireStart = null;
    this.endDrag();
  }

  /** A drag of a few pixels is a click, which picks the step and leaves it where it was. */
  private endDrag(): void {
    const d = this.dragging();
    if (!d) return;
    this.dragging.set(null);
    if (Math.abs(d.x - d.x0) + Math.abs(d.y - d.y0) < 4) return;
    const s = snap(d.x, d.y);
    this.moved.emit({ id: d.id, x: s.x, y: s.y });
  }

  protected pick(id: string): void {
    this.picked.emit(id);
  }

  /** Enter or Space picks a step; the arrow keys move it 10 px (50 with Shift). */
  protected key(ev: KeyboardEvent, b: Box): void {
    const step = ev.shiftKey ? 50 : 10;
    const by: Record<string, [number, number]> = {
      ArrowLeft: [-step, 0],
      ArrowRight: [step, 0],
      ArrowUp: [0, -step],
      ArrowDown: [0, step],
    };
    if (ev.key === 'Enter' || ev.key === ' ') {
      ev.preventDefault();
      this.picked.emit(b.node.id);
    } else if (by[ev.key]) {
      ev.preventDefault();
      const s = snap(b.x + by[ev.key][0], b.y + by[ev.key][1]);
      this.moved.emit({ id: b.node.id, x: s.x, y: s.y });
    }
  }
}
