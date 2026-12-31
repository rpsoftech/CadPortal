import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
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
    expect(http.expectOne(url).request.method).toBe('PUT');
    ask.mockRestore();
  });
});
