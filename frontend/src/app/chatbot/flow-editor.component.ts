import { KeyValuePipe } from '@angular/common';
import { HttpErrorResponse } from '@angular/common/http';
import { Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MatCheckboxModule } from '@angular/material/checkbox';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatProgressBarModule } from '@angular/material/progress-bar';
import { MatSelectModule } from '@angular/material/select';
import { MatSnackBar } from '@angular/material/snack-bar';
import { Router, RouterLink } from '@angular/router';
import { AuthService } from '../core/auth.service';
import {
  ApiStep,
  ChatbotApi,
  Flow,
  FlowInput,
  FlowNode,
  Graph,
  NodeType,
  StepCount,
} from './chatbot-api';
import {
  NODE_LABELS,
  NODE_TYPES,
  exitLabel,
  exits,
  newExitId,
  isGraph,
  newNode,
  pruneLinks,
  removeNode,
  renameExit,
  renameNode,
  setTarget,
  target,
} from './flow-model';
import { BotChatsComponent } from './chats.component';
import { FlowCanvasComponent } from './flow-canvas.component';
import { nodePos } from './canvas-geometry';
import { gone, whileInFront } from './live';
import { phoneNumbers } from './phone-numbers';

function message(e: unknown): string {
  if (e instanceof HttpErrorResponse) return e.error?.error ?? e.message;
  return String(e);
}

/**
 * Edits one flow: when it runs and its steps, each with its ways out. The steps show on a canvas
 * (drag to move, drag from a way out to link, click to edit beside it) or as a list, with the raw
 * JSON for anything neither shows. Both edit the same flow, and each step keeps its x and y.
 */
@Component({
  selector: 'app-flow-editor',
  host: { '(window:beforeunload)': 'warnUnload($event)' },
  imports: [
    KeyValuePipe,
    FormsModule,
    RouterLink,
    MatButtonModule,
    MatCheckboxModule,
    MatFormFieldModule,
    MatInputModule,
    MatProgressBarModule,
    MatSelectModule,
    BotChatsComponent,
    FlowCanvasComponent,
  ],
  templateUrl: './flow-editor.component.html',
  styleUrl: './flow-editor.component.css',
})
export class FlowEditorComponent {
  private readonly api = inject(ChatbotApi);
  private readonly snack = inject(MatSnackBar);
  private readonly router = inject(Router);
  private readonly auth = inject(AuthService);
  readonly id = input.required<string>();
  protected readonly labels = NODE_LABELS;
  protected readonly types = NODE_TYPES;
  protected readonly loaded = rxResource({
    params: () => Number(this.id()),
    stream: ({ params }) => this.api.flow(params),
  });
  protected readonly catalog = rxResource({ stream: () => this.api.catalog() });
  /** What the portal offers, once loaded. */
  protected readonly cat = computed(() =>
    this.catalog.hasValue() ? this.catalog.value() : undefined,
  );
  /** Counts of real visitors' chats, or of the test numbers' while a flow is being tried. */
  protected readonly testCounts = signal(false);
  protected readonly stats = rxResource({
    params: () => ({ id: Number(this.id()), test: this.testCounts() }),
    stream: ({ params }) => this.api.stats(params.id, params.test),
  });
  protected readonly draft = signal<FlowInput | null>(null);
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  protected readonly showJson = signal(false);
  protected jsonText = '';
  protected testNumbers = '';
  /** The flow as last loaded or saved, to tell whether anything was changed. */
  private clean = '';
  protected addType: NodeType = 'question';
  /** Canvas or list; the canvas edits one step at a time, beside it. */
  protected readonly view = signal<'canvas' | 'list'>('canvas');
  protected readonly selected = signal('');
  /** A copy of the graph for the canvas, made again on every edit so its boxes and links follow. */
  protected readonly canvasGraph = computed(() => {
    const d = this.draft();
    return d ? { ...d.graph, nodes: d.graph.nodes.map((n) => ({ ...n })) } : null;
  });
  protected readonly counts = computed(() => {
    const m = new Map<string, StepCount>();
    for (const s of this.stats.hasValue() ? this.stats.value() : []) m.set(s.node_id, s);
    return m;
  });

  constructor() {
    whileInFront(() => {
      if (!gone(this.stats.error())) this.stats.reload();
    });
    // Another flow's id: nothing of the last one stays.
    effect(() => {
      this.id();
      untracked(() => {
        this.draft.set(null);
        this.selected.set('');
        this.showJson.set(false);
        this.error.set('');
        this.busy.set(false);
      });
    });
    effect(() => {
      // fill reads the draft back; followed here, every edit would load the flow again.
      const f = this.loaded.hasValue() ? this.loaded.value() : null;
      if (f) untracked(() => this.fill(f));
    });
  }

  private fill(f: Flow): void {
    const { id: _id, updated_at: _u, ...rest } = f;
    rest.graph.settings ??= {};
    rest.graph.entries ??= [];
    this.draft.set(structuredClone(rest));
    this.readTestNumbers(rest.graph);
    this.clean = this.state();
  }

  private state(): string {
    return JSON.stringify([this.draft(), this.testNumbers]);
  }

  private readTestNumbers(g: Graph): void {
    this.testNumbers = (g.settings.test_numbers ?? []).join(', ');
  }

  protected graph(): Graph {
    return this.draft()!.graph;
  }

  private setGraph(g: Graph): void {
    this.draft.update((d) => (d ? { ...d, graph: g } : d));
  }

  protected exitsOf(n: FlowNode): string[] {
    return exits(n, this.cat());
  }

  protected exitLabel = exitLabel;

  protected targetOf(n: FlowNode, when: string): string {
    return target(this.graph(), n.id, when);
  }

  protected point(n: FlowNode, when: string, to: string): void {
    this.setGraph(setTarget(this.graph(), n.id, when, to));
  }

  protected rename(n: FlowNode, input: HTMLInputElement): void {
    const was = n.id;
    const to = input.value.trim();
    const g = this.graph();
    const next = /^[A-Za-z0-9_-]{1,40}$/.test(to) ? renameNode(g, was, to) : g;
    if (next === g) {
      input.value = was;
      if (to !== was) {
        this.snack.open(
          'A step id is 1 to 40 letters, digits, - or _, and used once in a flow',
          'OK',
          { duration: 4000 },
        );
      }
      return;
    }
    this.setGraph(next);
    if (this.selected() === was) this.selected.set(to);
  }

  /** Skipping a known answer needs a field, so it goes when the answer is saved nowhere. */
  protected setSaveTo(n: FlowNode, to: string | undefined): void {
    n.save_to = to;
    if (!to) delete n.skip_if_known;
    this.touch();
  }

  /** A GET has no body. */
  protected setMethod(a: ApiStep, method: ApiStep['method']): void {
    a.method = method;
    if (method === 'GET') delete a.body;
    this.touch();
  }

  protected add(): void {
    const g = this.graph();
    const n = newNode(g, this.addType);
    const i = g.nodes.findIndex((m) => m.id === this.selected());
    if (i >= 0) {
      // On the canvas the new step goes to the right of the one being edited, where that one shows.
      const at = nodePos(g.nodes[i], i);
      n.x = at.x + 260;
      n.y = at.y;
    }
    this.setGraph({ ...g, nodes: [...g.nodes, n] });
    this.selected.set(n.id);
  }

  /** The steps the editor shows: all of them in the list, only the picked one beside the canvas. */
  protected shown(g: Graph): FlowNode[] {
    if (this.view() === 'list') return g.nodes;
    const id = this.selected() || g.start;
    return g.nodes.filter((n) => n.id === id);
  }

  protected moveNode(ev: { id: string; x: number; y: number }): void {
    const g = this.graph();
    this.setGraph({
      ...g,
      nodes: g.nodes.map((n) => (n.id === ev.id ? { ...n, x: ev.x, y: ev.y } : n)),
    });
  }

  protected link(ev: { from: string; when: string; to: string }): void {
    const from = this.graph().nodes.find((n) => n.id === ev.from);
    // A step links to itself only where it can loop (a counter, or another page of a list).
    if (!from || (ev.from === ev.to && from.type !== 'set' && from.type !== 'api')) return;
    this.setGraph(setTarget(this.graph(), ev.from, ev.when, ev.to));
  }

  protected remove(n: FlowNode): void {
    this.setGraph(removeNode(this.graph(), n.id));
    if (this.selected() === n.id) this.selected.set('');
  }

  protected makeStart(n: FlowNode): void {
    this.setGraph({ ...this.graph(), start: n.id });
  }

  protected touch(): void {
    // ngModel edits change the draft in place; a new object tells the view.
    this.draft.update((d) => (d ? { ...d } : d));
  }

  /** After an edit that can take a way out away: its link goes with it. */
  protected tidy(n: FlowNode): void {
    this.setGraph(pruneLinks(this.graph(), n.id, this.cat()));
  }

  /** Renames a choice or a rule; its link keeps leading where it did. */
  protected renameWay(n: FlowNode, way: { id: string }, input: HTMLInputElement): void {
    const to = input.value.trim();
    if (to !== way.id) {
      const g = this.graph();
      const next = renameExit(g, n.id, way.id, to);
      if (next === g) {
        this.snack.open('An id is 1 to 40 letters, digits, - or _, and used once in a step', 'OK', {
          duration: 4000,
        });
      } else {
        this.setGraph(next);
        return;
      }
    }
    input.value = way.id;
  }

  protected toggleValidate(n: FlowNode, on: boolean): void {
    n.validate = on ? { pattern: '.+', error: '' } : undefined;
    this.tidy(n);
  }

  protected toggleFollowUp(n: FlowNode, on: boolean): void {
    n.follow_up = on ? { after: 'read', wait_seconds: 3600, text: '' } : undefined;
    this.touch();
  }

  protected addOption(n: FlowNode): void {
    n.options = [...(n.options ?? []), { id: newExitId(n.options, 'choice'), label: '' }];
    this.touch();
  }

  protected removeAt<T>(n: FlowNode, list: T[] | undefined, i: number): void {
    list?.splice(i, 1);
    this.tidy(n);
  }

  protected addRule(n: FlowNode): void {
    n.rules = [
      ...(n.rules ?? []),
      { id: newExitId(n.rules, 'rule'), var: 'text', op: 'contains', value: '' },
    ];
    this.touch();
  }

  protected addMap(n: FlowNode): void {
    n.api!.map = [...(n.api!.map ?? []), { var: '', path: '' }];
    this.touch();
  }

  protected openJson(): void {
    this.jsonText = this.asJson();
    this.showJson.set(true);
  }

  protected applyJson(): void {
    let g: unknown;
    try {
      g = JSON.parse(this.jsonText);
    } catch {
      this.snack.open('That is not valid JSON', 'OK', { duration: 4000 });
      return;
    }
    if (!isGraph(g)) {
      this.snack.open('That JSON is not a flow: it needs start, nodes and edges', 'OK', {
        duration: 4000,
      });
      return;
    }
    g.settings ??= {};
    this.setGraph(g);
    this.readTestNumbers(g); // saving writes the field's numbers back into the flow
    this.showJson.set(false);
  }

  protected save(): void {
    const d = this.draft();
    if (!d || this.busy()) return;
    d.graph.settings.test_numbers = phoneNumbers(this.testNumbers);
    this.busy.set(true);
    this.error.set('');
    const id = this.id();
    this.api.saveFlow(Number(id), d).subscribe({
      next: (f) => {
        if (this.id() !== id) return; // another flow is open by now
        this.fill(f);
        this.busy.set(false);
        this.snack.open('Flow saved', 'OK', { duration: 3000 });
      },
      error: (e) => {
        if (this.id() !== id) return;
        this.error.set(message(e));
        this.busy.set(false);
      },
    });
  }

  canLeave(): boolean {
    return (
      !this.unsaved() || confirm('Leave without saving? Your changes to this flow will be lost.')
    );
  }

  protected warnUnload(e: Event): void {
    if (this.unsaved()) e.preventDefault();
  }

  /** Not once signed out: nothing may hold back the sign-in screen. */
  private unsaved(): boolean {
    if (!this.auth.user() || !this.draft()) return false;
    const typed = this.showJson() && this.jsonText !== this.asJson();
    return typed || this.state() !== this.clean;
  }

  private asJson(): string {
    return JSON.stringify(this.graph(), null, 2);
  }

  protected deleteFlow(): void {
    if (this.busy() || !confirm('Remove this flow and its conversations?')) return;
    this.busy.set(true);
    this.error.set('');
    const id = this.id();
    this.api.deleteFlow(Number(id)).subscribe({
      next: () => {
        if (this.id() !== id) return; // another flow is open by now
        this.draft.set(null); // gone, so there is nothing to ask about on the way out
        this.router.navigate(['/chatbot']);
      },
      error: (e) => {
        if (this.id() !== id) return;
        this.error.set(message(e));
        this.busy.set(false);
      },
    });
  }
}
