import { HttpClient } from '@angular/common/http';
import { DOCUMENT, Injectable, computed, inject, signal } from '@angular/core';
import { Meta, Title } from '@angular/platform-browser';

/** The four pictures a firm can set. */
export type BrandPicture = 'paper' | 'logo' | 'mark' | 'icon';

/** A picture's address is empty when the firm has none. */
export interface Brand {
  firm_name: string;
  firm_short_name: string;
  color: string;
  text_color: string;
  paper_url: string;
  logo_url: string;
  mark_url: string;
  icon_url: string;
}

/** Shown until the server answers on a device that never saw it. It names no firm; index.html agrees. */
export const NEUTRAL_BRAND: Brand = {
  firm_name: 'CAD Portal',
  firm_short_name: 'CAD Portal',
  color: '#37474f',
  text_color: '#ffffff',
  paper_url: '',
  logo_url: '',
  mark_url: '',
  icon_url: '',
};

const KEY = 'cadportal.brand';

/**
 * The firm's names, colours and pictures from Settings, for every page and before sign-in. The last
 * answer is kept on the device, so the next visit starts in the firm's look, also without internet.
 */
@Injectable({ providedIn: 'root' })
export class BrandService {
  private readonly http = inject(HttpClient);
  private readonly title = inject(Title);
  private readonly meta = inject(Meta);
  private readonly document = inject(DOCUMENT);
  private readonly brand = signal<Brand>(this.kept());

  readonly name = computed(() => this.brand().firm_name);
  readonly shortName = computed(() => this.brand().firm_short_name);
  readonly logo = computed(() => this.brand().logo_url);
  readonly mark = computed(() => this.brand().mark_url);

  constructor() {
    this.show(NEUTRAL_BRAND.firm_name, this.brand());
  }

  /** Reads the brand; when that fails the page keeps the look it has. */
  load(): void {
    this.http.get<Brand>('/api/v1/brand').subscribe({ next: (b) => this.set(b), error: () => {} });
  }

  set(b: Brand): void {
    const before = this.name();
    this.brand.set(b);
    try {
      localStorage.setItem(KEY, JSON.stringify(b));
    } catch {
      // private window or full storage: the next visit asks the server first
    }
    this.show(before, b);
  }

  private show(before: string, b: Brand): void {
    const style = this.document.documentElement.style;
    style.setProperty('--brand-color', b.color);
    style.setProperty('--brand-text-color', b.text_color);
    this.meta.updateTag({ name: 'theme-color', content: b.color });
    this.meta.updateTag({ name: 'apple-mobile-web-app-title', content: b.firm_short_name });
    this.showIcon('icon', 'icon-32', b);
    this.showIcon('apple-touch-icon', 'icon-180', b);
    // Pages with a title of their own keep it.
    if (this.title.getTitle() === before) this.title.setTitle(b.firm_name);
  }

  /** The version is the server's: the icon's own and the colour behind it. A new one shows the new icon. */
  private showIcon(rel: string, name: string, b: Brand): void {
    const link = this.document.querySelector(`link[rel="${rel}"]`);
    const version = `${b.icon_url.split('?v=')[1] ?? 'default'}-${b.color.slice(1)}`;
    const href = `/api/v1/brand/images/${name}.png?v=${version}`;
    if (link && link.getAttribute('href') !== href) link.setAttribute('href', href);
  }

  private kept(): Brand {
    try {
      const b = JSON.parse(localStorage.getItem(KEY) ?? '') as Brand;
      return b.firm_name && b.color ? { ...NEUTRAL_BRAND, ...b } : NEUTRAL_BRAND;
    } catch {
      return NEUTRAL_BRAND;
    }
  }
}
