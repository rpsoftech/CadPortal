import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { AuthService } from '../core/auth.service';
import { ApiStep, Flow, FlowInput, FlowNode } from './chatbot-api';
import { FlowEditorComponent } from './flow-editor.component';

const flow = (id: number): Flow =>
  ({
    id,
    key: '',
    name: 'Flow ' + id,
    on: false,
    trigger_code: '',
    trigger_pattern: '',
    starts_on: '',
    ends_on: '',
    extra_days: 0,
    tz: 'Asia/Kolkata',
    updated_at: '2026-12-31T10:00:00Z',
    graph: {
      start: 'a',
      nodes: [
        { id: 'a', type: 'question', text: 'City?', save_to: 'city', skip_if_known: true },
        { id: 'b', type: 'end' },
      ],
      edges: [{ from: 'a', to: 'b' }],
      settings: { test_numbers: ['919800000001'] },
    },
  }) as Flow;

interface Inner {
  draft(): FlowInput | null;
  selected: { (): string; set(v: string): void };
  testNumbers: string;
  jsonText: string;
  rename(n: FlowNode, input: HTMLInputElement): void;
  setSaveTo(n: FlowNode, to: string | undefined): void;
  setMethod(a: ApiStep, m: 'GET' | 'POST'): void;
  applyJson(): void;
  openJson(): void;
  save(): void;
  deleteFlow(): void;
  touch(): void;
  canLeave(): boolean;
}

describe('FlowEditorComponent', () => {
  const user = signal<object | null>({ role: 'admin' });
  let http: HttpTestingController;
  let f: ComponentFixture<FlowEditorComponent>;
  let c: Inner;
  const text = () => (f.nativeElement as HTMLElement).textContent ?? '';

  function answerRest() {
    for (const r of http.match((q) => !/flows\/\d+$/.test(q.url))) {
      if (!r.cancelled) {
        r.flush(r.request.url.endsWith('catalog') ? { fields: [], checks: [], actions: [] } : []);
      }
    }
  }

  beforeEach(() => {
    user.set({ role: 'admin' });
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: AuthService, useValue: { user } },
      ],
    });
    http = TestBed.inject(HttpTestingController);
    f = TestBed.createComponent(FlowEditorComponent);
    c = f.componentInstance as unknown as Inner;
    f.componentRef.setInput('id', '1');
    f.detectChanges();
  });

  async function load() {
    http.expectOne('/api/v1/chatbot/flows/1').flush(flow(1));
    await settle();
  }

  /** Answers what the screen asks for beside the flow, until it asks nothing more. */
  async function settle() {
    for (let i = 0; i < 5; i++) {
      answerRest();
      await new Promise((r) => setTimeout(r));
      f.detectChanges();
    }
  }

  it('says when the flow cannot be loaded', async () => {
    http
      .expectOne('/api/v1/chatbot/flows/1')
      .flush({ error: 'not found' }, { status: 404, statusText: 'x' });
    await settle();
    expect(text()).toContain('The flow could not be loaded');
  });

  it('puts a taken step id back and keeps the step picked', async () => {
    await load();
    c.selected.set('a');
    const input = document.createElement('input');
    input.value = 'b';
    c.rename(c.draft()!.graph.nodes[0], input);
    expect(input.value).toBe('a');
    expect(c.selected()).toBe('a');
    input.value = 'two words';
    c.rename(c.draft()!.graph.nodes[0], input);
    expect(input.value).toBe('a');
    input.value = 'city';
    c.rename(c.draft()!.graph.nodes[0], input);
    expect(c.selected()).toBe('city');
    expect(c.draft()!.graph.start).toBe('city');
  });

  it('leaves nothing set that its screen no longer shows', async () => {
    await load();
    const n = c.draft()!.graph.nodes[0];
    c.setSaveTo(n, undefined);
    expect(n.skip_if_known).toBeUndefined();
    const a: ApiStep = { method: 'POST', url: 'https://x.in', body: '{}' };
    c.setMethod(a, 'GET');
    expect(a).toEqual({ method: 'GET', url: 'https://x.in' });
  });

  it('takes only a flow as JSON, its test numbers too', async () => {
    await load();
    const was = c.draft()!.graph;
    c.jsonText = '{"nodes": 3}';
    c.applyJson();
    expect(c.draft()!.graph).toBe(was);
    const g = flow(1).graph;
    g.settings.test_numbers = ['919800000002'];
    c.jsonText = JSON.stringify(g);
    c.applyJson();
    expect(c.testNumbers).toBe('919800000002');
  });

  it('never shows one flow under the id of another', async () => {
    await load();
    expect(c.draft()?.name).toBe('Flow 1');
    f.componentRef.setInput('id', '2');
    f.detectChanges();
    expect(c.draft()).toBeNull();
    http.expectOne('/api/v1/chatbot/flows/2').flush(flow(2));
    await settle();
    expect(c.draft()?.name).toBe('Flow 2');
  });

  afterEach(() => vi.unstubAllGlobals());

  const unload = () => {
    const e = new Event('beforeunload', { cancelable: true });
    window.dispatchEvent(e);
    return e.defaultPrevented;
  };

  it('asks before unsaved steps are left, and not otherwise', async () => {
    const ask = vi.fn(() => false);
    vi.stubGlobal('confirm', ask);
    expect(c.canLeave()).toBe(true); // nothing loaded yet
    await load();
    expect(c.canLeave()).toBe(true);
    expect(unload()).toBe(false);

    c.draft()!.graph.nodes[0].text = 'Town?';
    c.touch();
    expect(c.canLeave()).toBe(false);
    expect(unload()).toBe(true);
    user.set(null); // signed out: nothing holds the sign-in screen back
    expect(c.canLeave()).toBe(true);
    user.set({ role: 'admin' });

    c.save();
    c.save(); // one save at a time
    const sent = http.expectOne((r) => r.method === 'PUT');
    sent.flush({ ...flow(1), graph: (sent.request.body as FlowInput).graph });
    ask.mockClear();
    expect(c.canLeave()).toBe(true);
    c.testNumbers = '919800000009';
    expect(c.canLeave()).toBe(false);
    c.testNumbers = '919800000001';
    c.openJson();
    expect(c.canLeave()).toBe(true);
    c.jsonText += ' ';
    expect(c.canLeave()).toBe(false);
    expect(ask).toHaveBeenCalledTimes(2);
  });

  it('removes a flow once, and leaves without asking again', async () => {
    const ask = vi.fn(() => true);
    vi.stubGlobal('confirm', ask);
    const go = vi.spyOn(TestBed.inject(Router), 'navigate').mockResolvedValue(true);
    await load();
    c.draft()!.name = 'Changed';
    c.deleteFlow();
    await settle();
    const button = [...(f.nativeElement as HTMLElement).querySelectorAll('button')].find((b) =>
      b.textContent?.includes('Remove the flow'),
    )!;
    expect(button.disabled).toBe(true);
    c.deleteFlow();
    http
      .expectOne((r) => r.method === 'DELETE')
      .flush({ error: 'try again' }, { status: 500, statusText: 'x' });
    await settle();
    expect(text()).toContain('try again');
    expect(button.disabled).toBe(false);
    c.deleteFlow();
    http.expectOne((r) => r.method === 'DELETE').flush(null);
    expect(go).toHaveBeenCalledWith(['/chatbot']);
    ask.mockClear();
    expect(c.canLeave()).toBe(true);
    expect(ask).not.toHaveBeenCalled();
  });
});
