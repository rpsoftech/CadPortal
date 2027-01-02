import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { ExhibitionChatComponent, chatLink } from './exhibition-chat.component';

describe('chatLink', () => {
  it('uses the first number, digits only, and types the hello in', () => {
    expect(chatLink('+91 98765 43210, +91 98765 43211', 'Hi EXH4')).toBe(
      'https://wa.me/919876543210?text=Hi%20EXH4',
    );
  });

  it('gives nothing without a number', () => {
    expect(chatLink('', 'Hi')).toBe('');
    expect(chatLink('12', 'Hi')).toBe('');
  });
});

describe('ExhibitionChatComponent', () => {
  it('says when the chat cannot be loaded', async () => {
    TestBed.configureTestingModule({
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    });
    const f = TestBed.createComponent(ExhibitionChatComponent);
    f.componentRef.setInput('exhibitionId', 4);
    f.detectChanges();
    TestBed.inject(HttpTestingController)
      .expectOne((r) => r.url.endsWith('/exhibitions/4/chat'))
      .flush({ error: 'down' }, { status: 500, statusText: 'x' });
    await f.whenStable();
    expect((f.nativeElement as HTMLElement).textContent).toContain('could not be loaded');
  });
});
