import { PickDesign } from '../../core/exhibitions-api';
import { byCategory, cartLines, searchDesigns } from './pick-cart';

const designs: PickDesign[] = [
  { code: 'Lakshmiji-1-1', name: 'Lakshmi', size: '2 in', category: 'Idols' },
  { code: 'Ganesh-2-1', name: 'Ganesh', size: '', category: 'Idols', locked_alloy: '999' },
  { code: 'Ring-9', name: 'Ring', size: '', category: 'Rings' },
];

describe('pick cart', () => {
  it('turns the cart into order lines, a locked design keeping its alloy', () => {
    expect(
      cartLines(designs, {
        'Ring-9': { pieces: 2, purity: '92.5' },
        'Ganesh-2-1': { pieces: 3, purity: '92.5' },
        'Lakshmiji-1-1': { pieces: 0, purity: '999' },
      }),
    ).toEqual([
      { design_code: 'Ganesh-2-1', pieces: 3, purity: '999' },
      { design_code: 'Ring-9', pieces: 2, purity: '92.5' },
    ]);
  });

  it('groups by category and finds by code or name', () => {
    expect(byCategory(designs).map((g) => [g.category, g.designs.length])).toEqual([
      ['Idols', 2],
      ['Rings', 1],
    ]);
    expect(searchDesigns(designs, 'ganesh').map((d) => d.code)).toEqual(['Ganesh-2-1']);
    expect(searchDesigns(designs, ' ').length).toBe(3);
  });
});
