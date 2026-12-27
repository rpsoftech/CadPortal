import { chatLink, moveQuestion, unusedFields } from './chat-questions';
import { ChatQuestion } from '../core/exhibitions-api';

describe('chat questions', () => {
  const list: ChatQuestion[] = [
    { field: 'name', text: 'Name?' },
    { field: 'shop', text: 'Shop?' },
  ];

  it('moves a question up and down, not past the ends', () => {
    expect(moveQuestion(list, 1, -1).map((q) => q.field)).toEqual(['shop', 'name']);
    expect(moveQuestion(list, 0, 1).map((q) => q.field)).toEqual(['shop', 'name']);
    expect(moveQuestion(list, 0, -1)).toBe(list);
    expect(moveQuestion(list, 1, 1)).toBe(list);
    expect(list[0].field).toBe('name');
  });

  it('lists the details no question asks', () => {
    expect(unusedFields(list)).toEqual(['city']);
    expect(unusedFields([])).toEqual(['name', 'shop', 'city']);
  });

  it('builds the click-to-chat link', () => {
    expect(chatLink('+91 98765 43210', 'Hi, I visited GGJS (EXH4)')).toBe(
      'https://wa.me/919876543210?text=Hi%2C%20I%20visited%20GGJS%20(EXH4)',
    );
    expect(chatLink('123', 'Hi')).toBe('');
  });
});
