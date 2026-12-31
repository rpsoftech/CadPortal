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

    const next = setup();
    expect(next.brand.name()).toBe('Silver Line Exports');
    expect(next.title.getTitle()).toBe('Silver Line Exports');
    next.brand.load();
    next.http.expectOne('/api/v1/brand').flush('', { status: 502, statusText: 'Bad Gateway' });
    expect(next.brand.logo()).toBe(silver.logo_url);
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
