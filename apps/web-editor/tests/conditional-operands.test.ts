import { describe, expect, it } from 'vitest';
import { conditionalCellComparison, parseConditionalOperand } from '../src/spreadsheet/conditional-operands';

describe('conditional formatting comparisons with cell references', () => {
  it('uses a relative target and an absolute same-sheet operand in the preview', () => {
    expect(conditionalCellComparison('C2:C6', 'greater than or equal to', '$H$2'))
      .toBe('=AND(ISNUMBER(C2),ISNUMBER($H$2),C2>=$H$2)');
  });

  it('keeps a literal bound beside an absolute source for mixed comparisons', () => {
    expect(conditionalCellComparison('F2:F6', 'between', '25', '$H$3'))
      .toBe('=AND(ISNUMBER(F2),ISNUMBER($H$3),AND(F2>=25,F2<=$H$3))');
  });

  it('accepts ordinary numeric input and limits source operands to absolute local cells', () => {
    expect(parseConditionalOperand(' 1.25e2 ')).toEqual({ number: 125 });
    expect(parseConditionalOperand('=$h$2')).toEqual({ cell: '$H$2' });
    for (const input of ['H2', '$H2', '$H$2:$H$3', 'Other!$H$2', 'DATE(2026,12,3)', '0xff']) {
      expect(parseConditionalOperand(input)).toBeUndefined();
    }
  });
});
