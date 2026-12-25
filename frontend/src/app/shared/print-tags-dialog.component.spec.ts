import { describe, expect, it } from 'vitest';
import { parseTagCodes } from './print-tags-dialog.component';

describe('parseTagCodes', () => {
  it('splits on new lines, commas and spaces and drops blanks', () => {
    expect(parseTagCodes(' Lakshmiji-1-1,\nLakshmiji-1-2 ;  Ganesh-2-1\n\n')).toEqual([
      'Lakshmiji-1-1',
      'Lakshmiji-1-2',
      'Ganesh-2-1',
    ]);
    expect(parseTagCodes('   ')).toEqual([]);
  });
});
