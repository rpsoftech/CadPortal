import { provideZonelessChangeDetection } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { Graph, StepCount } from './chatbot-api';
import { FlowCanvasComponent } from './flow-canvas.component';

const graph: Graph = {
  start: 'ask',
  nodes: [
    { id: 'ask', type: 'question', text: 'City?', x: 40, y: 40 },
    { id: 'end', type: 'end', x: 400, y: 40 },
    { id: 'loose', type: 'message', text: 'Hi' },
  ],
  edges: [{ from: 'ask', to: 'end' }],
  settings: {},
};

function mount(counts = new Map<string, StepCount>()) {
  TestBed.configureTestingModule({ providers: [provideZonelessChangeDetection()] });
  const f = TestBed.createComponent(FlowCanvasComponent);
  f.componentRef.setInput('graph', graph);
  f.componentRef.setInput('counts', counts);
  f.detectChanges();
  return f;
}

describe('FlowCanvasComponent', () => {
  it('draws a box per step and a link per way out that goes somewhere', () => {
    const f = mount(new Map([['ask', { node_id: 'ask', reached: 5, branches: { next: 3 } }]]));
    const el = f.nativeElement as HTMLElement;
    expect(el.querySelectorAll('g.box').length).toBe(3);
    expect(el.querySelectorAll('path.link').length).toBe(1);
    expect(el.querySelector('path.link.hot')).not.toBeNull();
    expect(el.querySelector('.reached')?.textContent?.trim()).toBe('5');
    expect(el.querySelector('.count')?.textContent?.trim()).toBe('3');
    expect(el.querySelector('g.box.start')?.getAttribute('aria-label')).toContain('first step');
  });

  it('takes a link dropped anywhere on a box, its dots and count too', () => {
    const f = mount(new Map([['ask', { node_id: 'ask', reached: 5, branches: {} }]]));
    const el = f.nativeElement as HTMLElement;
    for (const part of ['.port', '.reached', '.title', '.body']) {
      expect(el.querySelector(part)!.closest('[data-node]')?.getAttribute('data-node')).toBe('ask');
    }
  });

  it('picks a step with Enter and moves it with the arrow keys', () => {
    const f = mount();
    const picked: string[] = [];
    const moved: { id: string; x: number; y: number }[] = [];
    f.componentInstance.picked.subscribe((id) => picked.push(id));
    f.componentInstance.moved.subscribe((m) => moved.push(m));
    const box = (f.nativeElement as HTMLElement).querySelector<SVGGElement>('g.box')!;
    box.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
    box.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowRight', bubbles: true }));
    box.dispatchEvent(
      new KeyboardEvent('keydown', { key: 'ArrowDown', shiftKey: true, bubbles: true }),
    );
    expect(picked).toEqual(['ask']);
    expect(moved).toEqual([
      { id: 'ask', x: 50, y: 40 },
      { id: 'ask', x: 40, y: 90 },
    ]);
  });

  it('starts a drag or a link only with the main button, and ends it when the touch is cancelled', () => {
    const f = mount();
    const el = f.nativeElement as HTMLElement;
    const press = (part: string, button: number) => {
      el.querySelector(part)!.dispatchEvent(
        new MouseEvent('pointerdown', { button, bubbles: true }),
      );
      f.detectChanges();
    };
    press('.port', 2);
    expect(el.querySelector('.wire')).toBeNull();
    press('.port', 0);
    expect(el.querySelector('.wire')).not.toBeNull();
    el.querySelector('svg')!.dispatchEvent(new MouseEvent('pointercancel'));
    f.detectChanges();
    expect(el.querySelector('.wire')).toBeNull();
  });
});
