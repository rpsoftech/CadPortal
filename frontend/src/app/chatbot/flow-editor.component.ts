import { DatePipe, JsonPipe, KeyValuePipe } from '@angular/common';
import { HttpErrorResponse } from '@angular/common/http';
import { Component, computed, effect, inject, input, signal } from '@angular/core';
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
import {
  Catalog,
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
  newNode,
  removeNode,
  renameNode,
  setTarget,
  target,
} from './flow-model';

function message(e: unknown): string {
  if (e instanceof HttpErrorResponse) return e.error?.error ?? e.message;
  return String(e);
}

/**
 * Edits one flow: when it runs and its steps, each with its ways out. The drag-and-drop canvas comes
 * later on the same flow format (each step already keeps x and y); until then the steps are a list,
 * with the raw JSON for anything the list does not show.
 */
@Component({
  selector: 'app-flow-editor',
  imports: [
    DatePipe,
    JsonPipe,
    KeyValuePipe,
    FormsModule,
    RouterLink,
    MatButtonModule,
    MatCheckboxModule,
    MatFormFieldModule,
    MatInputModule,
    MatProgressBarModule,
    MatSelectModule,
  ],
  templateUrl: './flow-editor.component.html',
  styleUrl: './flow-editor.component.css',
})
export class FlowEditorComponent {
  private readonly api = inject(ChatbotApi);
  private readonly snack = inject(MatSnackBar);
  private readonly router = inject(Router);
  readonly id = input.required<string>();
  protected readonly labels = NODE_LABELS;
  protected readonly types = NODE_TYPES;
  protected readonly loaded = rxResource({
    params: () => Number(this.id()),
    stream: ({ params }) => this.api.flow(params),
  });
  protected readonly catalog = rxResource({ stream: () => this.api.catalog() });
  protected readonly stats = rxResource({
    params: () => Number(this.id()),
    stream: ({ params }) => this.api.stats(params),
  });
  protected readonly convs = rxResource({
    params: () => Number(this.id()),
    stream: ({ params }) => this.api.conversations(params),
  });
  protected readonly draft = signal<FlowInput | null>(null);
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  protected readonly showJson = signal(false);
  protected jsonText = '';
  protected testNumbers = '';
  protected addType: NodeType = 'question';
  protected readonly counts = computed(() => {
    const m = new Map<string, StepCount>();
    for (const s of this.stats.value() ?? []) m.set(s.node_id, s);
    return m;
  });

  constructor() {
    effect(() => {
      const f = this.loaded.value();
      if (f) this.fill(f);
    });
  }

  private fill(f: Flow): void {
    const { id: _id, updated_at: _u, ...rest } = f;
    rest.graph.settings ??= {};
    rest.graph.entries ??= [];
    this.draft.set(structuredClone(rest));
    this.testNumbers = (rest.graph.settings.test_numbers ?? []).join(', ');
  }

  protected graph(): Graph {
    return this.draft()!.graph;
  }

  private setGraph(g: Graph): void {
    this.draft.update((d) => (d ? { ...d, graph: g } : d));
  }

  protected exitsOf(n: FlowNode): string[] {
    return exits(n, this.catalog.value() as Catalog | undefined);
  }

  protected exitLabel = exitLabel;

  protected targetOf(n: FlowNode, when: string): string {
    return target(this.graph(), n.id, when);
  }

  protected point(n: FlowNode, when: string, to: string): void {
    this.setGraph(setTarget(this.graph(), n.id, when, to));
  }

  protected rename(n: FlowNode, to: string): void {
    to = to.trim();
    if (!/^[A-Za-z0-9_-]{1,40}$/.test(to)) {
      this.snack.open('A step id is 1 to 40 letters, digits, - or _', 'OK', { duration: 4000 });
      return;
    }
    this.setGraph(renameNode(this.graph(), n.id, to));
  }

  protected add(): void {
    const g = this.graph();
    this.setGraph({ ...g, nodes: [...g.nodes, newNode(g, this.addType)] });
  }

  protected remove(n: FlowNode): void {
    this.setGraph(removeNode(this.graph(), n.id));
  }

  protected makeStart(n: FlowNode): void {
    this.setGraph({ ...this.graph(), start: n.id });
  }

  protected touch(): void {
    // ngModel edits change the draft in place; a new object tells the view.
    this.draft.update((d) => (d ? { ...d } : d));
  }

  protected toggleValidate(n: FlowNode, on: boolean): void {
    n.validate = on ? { pattern: '.+', error: '' } : undefined;
    this.touch();
  }

  protected toggleFollowUp(n: FlowNode, on: boolean): void {
    n.follow_up = on ? { after: 'read', wait_seconds: 3600, text: '' } : undefined;
    this.touch();
  }

  protected addOption(n: FlowNode): void {
    n.options = [...(n.options ?? []), { id: `choice${(n.options ?? []).length + 1}`, label: '' }];
    this.touch();
  }

  protected removeAt<T>(list: T[] | undefined, i: number): void {
    list?.splice(i, 1);
    this.touch();
  }

  protected addRule(n: FlowNode): void {
    n.rules = [
      ...(n.rules ?? []),
      { id: `rule${(n.rules ?? []).length + 1}`, var: 'text', op: 'contains', value: '' },
    ];
    this.touch();
  }

  protected addMap(n: FlowNode): void {
    n.api!.map = [...(n.api!.map ?? []), { var: '', path: '' }];
    this.touch();
  }

  protected openJson(): void {
    this.jsonText = JSON.stringify(this.graph(), null, 2);
    this.showJson.set(true);
  }

  protected applyJson(): void {
    try {
      const g = JSON.parse(this.jsonText) as Graph;
      g.settings ??= {};
      this.setGraph(g);
      this.showJson.set(false);
    } catch {
      this.snack.open('That is not valid JSON', 'OK', { duration: 4000 });
    }
  }

  protected save(): void {
    const d = this.draft();
    if (!d) return;
    d.graph.settings.test_numbers = this.testNumbers
      .split(/[\s,]+/)
      .map((x) => x.replace(/\D/g, ''))
      .filter(Boolean);
    this.busy.set(true);
    this.error.set('');
    this.api.saveFlow(Number(this.id()), d).subscribe({
      next: (f) => {
        this.fill(f);
        this.busy.set(false);
        this.snack.open('Flow saved', 'OK', { duration: 3000 });
      },
      error: (e) => {
        this.error.set(message(e));
        this.busy.set(false);
      },
    });
  }

  protected deleteFlow(): void {
    if (!confirm('Remove this flow and its conversations?')) return;
    this.api.deleteFlow(Number(this.id())).subscribe({
      next: () => this.router.navigate(['/chatbot']),
      error: (e) => this.error.set(message(e)),
    });
  }
}
