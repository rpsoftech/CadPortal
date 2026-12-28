import { describe, expect, it } from 'vitest';
import { pagePath } from './app';

describe('pagePath', () => {
  it('leaves out the query and fragment, so a filter change is the same page', () => {
    expect(pagePath('/?q=ganesh&metal=999')).toBe('/');
    expect(pagePath('/designs/AB-1#media')).toBe('/designs/AB-1');
    expect(pagePath('/orders')).toBe('/orders');
  });
});
