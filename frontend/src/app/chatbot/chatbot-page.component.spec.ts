import { provideHttpClient } from '@angular/common/http';
import {
  HttpTestingController,
  TestRequest,
  provideHttpClientTesting,
} from '@angular/common/http/testing';
import { TestbedHarnessEnvironment } from '@angular/cdk/testing/testbed';
import { TestBed } from '@angular/core/testing';
import { MATERIAL_ANIMATIONS } from '@angular/material/core';
import { MatTabGroupHarness } from '@angular/material/tabs/testing';
import { provideRouter } from '@angular/router';
import { ChatbotPageComponent } from './chatbot-page.component';

describe('chat bot settings', () => {
  it('never sends an empty secret, and removes one only after asking', () => {
    TestBed.configureTestingModule({
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    });
    const http = TestBed.inject(HttpTestingController);
    const c = TestBed.createComponent(ChatbotPageComponent).componentInstance as unknown as {
      secretName: string;
      secretValue: string;
      error: () => string;
      saveApiSecret: () => void;
      removeApiSecret: (name: string) => void;
    };
    const url = '/api/v1/chatbot/secrets/shop_key';
    c.secretName = 'shop_key';
    c.secretValue = ' ';
    c.saveApiSecret();
    http.expectNone(url);
    expect(c.error()).toContain('value');

    const ask = vi.spyOn(window, 'confirm').mockReturnValue(false);
    c.removeApiSecret('shop_key');
    http.expectNone(url);
    ask.mockReturnValue(true);
    c.removeApiSecret('shop_key');
    c.removeApiSecret('shop_key'); // pressed twice: asked once
    expect(http.expectOne(url).request.method).toBe('PUT');
    ask.mockRestore();
  });

  it('says when the flows or the settings cannot be loaded', async () => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: MATERIAL_ANIMATIONS, useValue: { animationsDisabled: true } },
      ],
    });
    const http = TestBed.inject(HttpTestingController);
    const f = TestBed.createComponent(ChatbotPageComponent);
    f.detectChanges();
    for (const u of ['flows', 'settings']) {
      http
        .expectOne('/api/v1/chatbot/' + u)
        .flush({ error: 'down' }, { status: 500, statusText: 'x' });
    }
    await f.whenStable();
    const el = f.nativeElement as HTMLElement;
    expect(el.textContent).toContain('The flows could not be loaded');
    const tabs = await TestbedHarnessEnvironment.loader(f).getHarness(MatTabGroupHarness);
    await tabs.selectTab({ label: 'Settings' });
    await f.whenStable();
    expect(el.textContent).toContain('The settings could not be loaded');
  });

  it('has no chats screen, so no asking for news, outside its tab', async () => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: MATERIAL_ANIMATIONS, useValue: { animationsDisabled: true } },
      ],
    });
    const http = TestBed.inject(HttpTestingController);
    const f = TestBed.createComponent(ChatbotPageComponent);
    const el = f.nativeElement as HTMLElement;
    const answer = (r: TestRequest) =>
      r.flush(
        r.request.url.endsWith('settings')
          ? { handoff_numbers: [], api_hosts: [], secrets: [] }
          : [],
      );
    const tabs = async (label: string) => {
      f.detectChanges();
      for (const r of http.match(() => true)) if (!r.cancelled) answer(r);
      const group = await TestbedHarnessEnvironment.loader(f).getHarness(MatTabGroupHarness);
      const done = group.selectTab({ label });
      await new Promise((r) => setTimeout(r, 20));
      for (const r of http.match(() => true)) if (!r.cancelled) answer(r);
      await done;
    };
    await tabs('Chats');
    expect(el.querySelector('app-bot-chats')).not.toBeNull();
    await tabs('Flows');
    expect(el.querySelector('app-bot-chats')).toBeNull();
  });
});
