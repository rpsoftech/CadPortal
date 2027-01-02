import { phoneNumbers } from './phone-numbers';

describe('phoneNumbers', () => {
  it('keeps a number typed with spaces in one piece', () => {
    expect(phoneNumbers('+91 98765 43210, 919876543211')).toEqual(['919876543210', '919876543211']);
    expect(phoneNumbers('+91-98765-43210\n+971 50 123 4567')).toEqual([
      '919876543210',
      '971501234567',
    ]);
  });

  it('takes whole numbers apart at a space', () => {
    expect(phoneNumbers('919876543210 919876543211')).toEqual(['919876543210', '919876543211']);
    expect(phoneNumbers(' , ')).toEqual([]);
  });
});
