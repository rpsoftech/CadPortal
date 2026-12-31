import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { Title } from '@angular/platform-browser';
import { beforeEach, describe, expect, it } from 'vitest';
import indexHtml from '../../index.html' with { loader: 'text' };
import { Brand, BrandService, NEUTRAL_BRAND } from './brand.service';

const silver: Brand = {
  ...NEUTRAL_BRAND,
  firm_name: 'Silver Line Exports',
  firm_short_name: 'Silver Line',
  color: '#003366',
  text_color: '#ffee99',
  logo_url: '/api/v1/brand/images/logo.png?v=1',
  icon_url: '/api/v1/brand/images/icon.png?v=0a1b',
};

function setup(title = NEUTRAL_BRAND.firm_name) {
  TestBed.resetTestingModule();
  TestBed.configureTestingModule({ providers: [provideHttpClient(), provideHttpClientTesting()] });
  TestBed.inject(Title).setTitle(title);
  return {
    brand: TestBed.inject(BrandService),
    http: TestBed.inject(HttpTestingController),
    title: TestBed.inject(Title),
  };
}

describe('BrandService', () => {
  beforeEach(() => localStorage.clear());

  it('starts neutral, then shows the firm and keeps it for the next visit', () => {
    const t = setup();
    expect(t.brand.name()).toBe('CAD Portal');
    expect(t.brand.logo()).toBe('');
    t.brand.load();
    t.http.expectOne('/api/v1/brand').flush(silver);
    expect(t.brand.shortName()).toBe('Silver Line');
    expect(t.title.getTitle()).toBe('Silver Line Exports');
    const style = document.documentElement.style;
    expect(style.getPropertyValue('--brand-color')).toBe('#003366');
    expect(document.querySelector('meta[name=theme-color]')?.getAttribute('content')).toBe(
      '#003366',
    );
    expect(style.getPropertyValue('--brand-text-color')).toBe('#ffee99');
    expect(
      document.querySelector('meta[name=apple-mobile-web-app-title]')?.getAttribute('content'),
    ).toBe('Silver Line');

    const next = setup();
    expect(next.brand.name()).toBe('Silver Line Exports');
    expect(next.title.getTitle()).toBe('Silver Line Exports');
    next.brand.load();
    next.http.expectOne('/api/v1/brand').flush('', { status: 502, statusText: 'Bad Gateway' });
    expect(next.brand.logo()).toBe(silver.logo_url);
  });

  it('follows a change from one firm to another, in the title and the icons', () => {
    for (const rel of ['icon', 'apple-touch-icon']) {
      const link = document.createElement('link');
      link.rel = rel;
      document.head.append(link);
    }
    const href = (rel: string) =>
      document.querySelector(`link[rel="${rel}"]`)?.getAttribute('href');
    const t = setup();
    t.brand.set(silver);
    expect(href('icon')).toBe('/api/v1/brand/images/icon-32.png?v=0a1b-003366');
    expect(href('apple-touch-icon')).toBe('/api/v1/brand/images/icon-180.png?v=0a1b-003366');
    t.brand.set({ ...silver, firm_name: 'Moon Gems', icon_url: '' });
    expect(t.title.getTitle()).toBe('Moon Gems');
    expect(href('icon')).toBe('/api/v1/brand/images/icon-32.png?v=default-003366');
  });

  it('leaves the title of a page that has its own', () => {
    const t = setup('Sign in');
    t.brand.set(silver);
    expect(t.title.getTitle()).toBe('Sign in');
  });

  it('ignores a broken copy on the device', () => {
    localStorage.setItem('cadportal.brand', '{"firm_name":');
    expect(setup().brand.name()).toBe('CAD Portal');
  });

  it('agrees with the page as it is first loaded', () => {
    expect(indexHtml).toContain(`<title>${NEUTRAL_BRAND.firm_name}</title>`);
    expect(indexHtml).toContain(`name="theme-color" content="${NEUTRAL_BRAND.color}"`);
    expect(indexHtml).toContain('href="/api/v1/brand/manifest.webmanifest"');
  });
});
