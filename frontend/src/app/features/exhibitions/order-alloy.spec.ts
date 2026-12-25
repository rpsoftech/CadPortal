import { describe, expect, it } from 'vitest';
import { OrderAlloyMemory } from './order-alloy';

describe('OrderAlloyMemory', () => {
  const make = () => new OrderAlloyMemory(() => '22KY');

  it('starts with the portal default alloy', () => {
    expect(make().current()).toBe('22KY');
  });

  it('keeps the alloy staff picked for the next designs', () => {
    const m = make();
    m.pick('14KY');
    expect(m.current()).toBe('14KY');
    m.pick('22KY');
    expect(m.current()).toBe('22KY');
  });

  it('does not remember the alloy of a locked design', () => {
    const m = make();
    m.pick('14KY');
    m.pick('999', '999');
    expect(m.current()).toBe('14KY');
  });

  it('gives a locked design its own alloy', () => {
    const m = make();
    m.pick('14KY');
    expect(m.forLine('999', '14KY')).toBe('999');
  });

  it('goes back to the remembered alloy when a locked design is swapped for an open one', () => {
    const m = make();
    m.pick('14KY');
    expect(m.forLine('', '999', '999')).toBe('14KY');
  });

  it('leaves an alloy staff chose on an open design as it is', () => {
    const m = make();
    m.pick('14KY');
    expect(m.forLine('', '18KR')).toBe('18KR');
  });

  it('fills a line with no alloy yet', () => {
    const m = make();
    m.pick('14KY');
    expect(m.forLine('', '')).toBe('14KY');
  });

  it('starts over from a saved order', () => {
    const m = make();
    m.pick('14KY');
    m.reset('18KY');
    expect(m.current()).toBe('18KY');
    m.reset();
    expect(m.current()).toBe('22KY');
  });
});
