import { localizeMessage, t } from '../i18n';

export const ruleOperators = [
  ['between', 'workbookRuleBetween'], ['notBetween', 'workbookRuleNotBetween'],
  ['equal', 'workbookRuleEqual'], ['notEqual', 'workbookRuleNotEqual'],
  ['greaterThan', 'workbookRuleGreaterThan'], ['greaterThanOrEqual', 'workbookRuleGreaterThanOrEqual'],
  ['lessThan', 'workbookRuleLessThan'], ['lessThanOrEqual', 'workbookRuleLessThanOrEqual'],
] as const;

export const ruleField = 'block w-full min-h-10 rounded-md border border-slate-300 px-2 py-1.5 text-sm text-slate-900';

export function canonicalRuleRange(range: string) {
  const [start, end] = range.replaceAll('$', '').trim().toUpperCase().split(':');
  return end && end !== start ? `${start}:${end}` : start;
}

export function ruleProblem(cause: unknown): string {
  const detail = (cause instanceof Error ? cause.message : String(cause)).replace(/^operation \d+: /, '');
  if (detail.endsWith('overlaps an existing rule that cannot be edited')) return t('workbookRuleOverlap');
  if (detail.endsWith('priority is in use or unavailable')) return t('workbookRulePriorityOccupied');
  if (detail.endsWith('no editable rule matches this range') || detail.endsWith('no editable rule matches this range and priority')) return t('workbookRuleNoSupported');
  return localizeMessage(detail);
}
