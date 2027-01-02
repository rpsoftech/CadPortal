import { chatLink } from './exhibition-chat.component';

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
