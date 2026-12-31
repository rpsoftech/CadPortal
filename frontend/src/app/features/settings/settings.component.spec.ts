import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { beforeEach, describe, expect, it } from 'vitest';
import { BrandService, NEUTRAL_BRAND } from '../../core/brand.service';
import { PortalSettings, SettingsComponent } from './settings.component';

const settings = {
  whatsapp_api_url: '',
  public_base_url: '',
  otp_template: '',
  welcome_template: '',
  contact_name: '',
  contact_numbers: '',
  send_interval_seconds: 20,
  staff_otp_required: false,
  firm_name: '',
  firm_short_name: '',
  modules: {},
  module_list: [],
  placeholders: [],
  built_in: { otp_template: '', welcome_template: '' },
  brand: NEUTRAL_BRAND,
  order_prefix: 'ORD-',
  exhibition_order_prefix: 'EXO-',
} as unknown as PortalSettings;

async function setup() {
  TestBed.configureTestingModule({
    providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
  });
  const http = TestBed.inject(HttpTestingController);
  const fixture = TestBed.createComponent(SettingsComponent);
  const el = fixture.nativeElement as HTMLElement;
  const settle = async () => {
    for (let i = 0; i < 4; i++) {
      await Promise.resolve();
      fixture.detectChanges();
      await new Promise((r) => setTimeout(r));
    }
  };
  await settle();
  http.expectOne('/api/v1/settings').flush(settings);
  await settle();
  const box = (label: string) =>
    [...el.querySelectorAll('mat-form-field')]
      .find((f) => f.querySelector('mat-label')?.textContent?.trim() === label)!
      .querySelector('input')!;
  const type = async (label: string, value: string) => {
    box(label).value = value;
    box(label).dispatchEvent(new Event('input'));
    await settle();
  };
  return { http, el, settle, box, type };
}

describe('Settings: brand and order numbers', () => {
  beforeEach(() => localStorage.clear());

  it('shows how the next numbers look and saves an empty prefix as a choice', async () => {
    const t = await setup();
    expect(t.box('Orders').value).toBe('ORD-');
    expect(t.el.textContent).toContain('Looks like EXO-0001');
    await t.type('Orders', '');
    expect(t.el.textContent).toContain('Looks like 0001');
    t.el.querySelector('form')!.dispatchEvent(new Event('submit'));
    const req = t.http.expectOne((r) => r.method === 'PUT');
    expect(req.request.body).toMatchObject({
      order_prefix: '',
      exhibition_order_prefix: 'EXO-',
      brand_color: '#37474f',
    });
  });

  it('saves a picture at once and keeps what is typed in the form', async () => {
    const t = await setup();
    await t.type('Firm name', 'Silver Line');
    const file = t.el.querySelector<HTMLInputElement>('[aria-label="App icon file"]')!;
    const files = [new File(['x'], 'icon.png', { type: 'image/png' })];
    Object.defineProperty(file, 'files', { value: files });
    file.dispatchEvent(new Event('change'));
    const url = '/api/v1/brand/images/icon.png?v=2';
    t.http.expectOne('/api/v1/settings/brand/icon').flush({ ...NEUTRAL_BRAND, icon_url: url });
    await t.settle();
    expect(t.el.querySelector('app-brand-pictures img')?.getAttribute('src')).toBe(url);
    expect(t.box('Firm name').value).toBe('Silver Line');
    expect(TestBed.inject(BrandService).name()).toBe('CAD Portal');
  });

  it('says why a picture was refused', async () => {
    const t = await setup();
    const file = t.el.querySelector<HTMLInputElement>('[aria-label="App icon file"]')!;
    Object.defineProperty(file, 'files', { value: [new File(['x'], 'icon.png')] });
    file.dispatchEvent(new Event('change'));
    t.http
      .expectOne('/api/v1/settings/brand/icon')
      .flush({ error: 'the app icon must be square' }, { status: 400, statusText: 'Bad Request' });
    await t.settle();
    expect(t.el.querySelector('app-brand-pictures [role=alert]')?.textContent).toContain('square');
  });
});
