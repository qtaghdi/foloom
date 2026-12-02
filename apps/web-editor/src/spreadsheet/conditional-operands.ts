type ConditionalOperand = { number: number } | { cell: string };

export function parseConditionalOperand(input: string | undefined): ConditionalOperand | undefined {
  const value = input?.trim();
  if (!value) return undefined;
  const reference = value.replace(/^=/, '');
  if (/^\$[A-Z]{1,3}\$[1-9]\d{0,6}$/i.test(reference)) return { cell: reference.toUpperCase() };
  if (!/^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:e[+-]?\d+)?$/i.test(value)) return undefined;
  const number = Number(value);
  return Number.isFinite(number) ? { number } : undefined;
}

export function conditionalCellComparison(range: string, criteria: string | undefined, first: string | undefined, second?: string): string | undefined {
  const lower = parseConditionalOperand(first);
  const upper = parseConditionalOperand(second);
  if (!lower || (!('cell' in lower) && (!upper || !('cell' in upper)))) return undefined;
  const target = range.split(':')[0]?.replaceAll('$', '').toUpperCase();
  if (!target || !/^[A-Z]{1,3}[1-9]\d{0,6}$/.test(target)) return undefined;
  const expression = (operand: ConditionalOperand) => 'cell' in operand ? operand.cell : String(operand.number);
  const start = expression(lower);
  const required = [target];
  if ('cell' in lower) required.push(lower.cell);
  if (upper && 'cell' in upper) required.push(upper.cell);
  let comparison: string;
  switch (criteria) {
    case 'between':
    case 'not between': {
      if (!upper) return undefined;
      const end = expression(upper);
      comparison = criteria === 'between'
        ? `AND(${target}>=${start},${target}<=${end})`
        : `OR(${target}<${start},${target}>${end})`;
      break;
    }
    case '>':
    case 'greater than': comparison = `${target}>${start}`; break;
    case '>=':
    case 'greater than or equal to': comparison = `${target}>=${start}`; break;
    case '<':
    case 'less than': comparison = `${target}<${start}`; break;
    case '<=':
    case 'less than or equal to': comparison = `${target}<=${start}`; break;
    case '=':
    case '==':
    case 'equal to': comparison = `${target}=${start}`; break;
    case '!=':
    case 'not equal to': comparison = `${target}<>${start}`; break;
    default: return undefined;
  }
  const numeric = required.map(address => `ISNUMBER(${address})`).join(',');
  return `=AND(${numeric},${comparison})`;
}
