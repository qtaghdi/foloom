import { For, Show, createSignal } from 'solid-js';
import type { DataValidation, ValidationOperation, ValidationRule } from '../contracts';
import { buttonClass, quietButtonClass } from './editor-chrome';
import { t } from '../i18n';
import { parseConditionalOperand } from '../spreadsheet/conditional-operands';
import { canonicalRuleRange, ruleField as field, ruleOperators as operators, ruleProblem } from './workbook-rule-fields';

const listSourceRange = /^=?\$?[A-Z]{1,3}\$?[1-9][0-9]*(?::\$?[A-Z]{1,3}\$?[1-9][0-9]*)?$/i;

export interface ValidationActions {
  target(): { sheets: string[]; sheet: string; range: string };
  read(sheet: string, range: string): Promise<DataValidation[]>;
  write(operation: ValidationOperation): Promise<void>;
}

export function WorkbookValidation(props: { actions: ValidationActions; disabled: boolean }) {
  let dialog!: HTMLDialogElement;
  const [sheets, setSheets] = createSignal<string[]>([]);
  const [sheet, setSheet] = createSignal('');
  const [range, setRange] = createSignal('A1');
  const [type, setType] = createSignal<ValidationRule['type']>('list');
  const [useRange, setUseRange] = createSignal(false);
  const [sourceRange, setSourceRange] = createSignal('');
  const [options, setOptions] = createSignal('');
  const [operator, setOperator] = createSignal('between');
  const [minimum, setMinimum] = createSignal('');
  const [maximum, setMaximum] = createSignal('');
  const [allowBlank, setAllowBlank] = createSignal(true);
  const [busy, setBusy] = createSignal(false);
  const [notice, setNotice] = createSignal('');
  const [error, setError] = createSignal('');
  const hasMaximum = () => operator() === 'between' || operator() === 'notBetween';

  const resetRule = () => {
    setType('list');
    setOptions('');
    setSourceRange('');
    setUseRange(false);
    setOperator('between');
    setMinimum('');
    setMaximum('');
    setAllowBlank(true);
  };

  const open = () => {
    const target = props.actions.target();
    setSheets(target.sheets);
    setSheet(target.sheet);
    setRange(target.range);
    setNotice('');
    setError('');
    resetRule();
    dialog.showModal();
  };

  const action = async (work: () => Promise<void>) => {
    if (busy()) return;
    setBusy(true);
    setNotice('');
    setError('');
    try { await work(); }
    catch (cause) { setError(ruleProblem(cause)); }
    finally { setBusy(false); }
  };

  const read = () => action(async () => {
    const rules = await props.actions.read(sheet(), range());
    const target = canonicalRuleRange(range());
    const matching = rules.filter(rule => canonicalRuleRange(rule.range) === target);
    if (matching.length !== 1) {
      setNotice(rules.length ? t('workbookRuleOverlap') : t('workbookRuleMissing'));
      return;
    }
    const rule = matching[0]!;
    if (rule.type === 'list' && rule.formula1?.startsWith('"') && rule.formula1?.endsWith('"')) {
      setType('list');
      setUseRange(false);
      setOptions(rule.formula1.slice(1, -1).split(',').join('\n'));
    } else if (rule.type === 'list' && rule.namedList) {
      setType('list');
      setUseRange(true);
      setSourceRange(rule.namedList.name);
    } else if (rule.type === 'list' && rule.formula1 && listSourceRange.test(rule.formula1)) {
      setType('list');
      setUseRange(true);
      setSourceRange(rule.formula1.replace(/^=/, ''));
    } else if ((rule.type === 'whole' || rule.type === 'decimal') && rule.formula1 && parseConditionalOperand(rule.formula1) &&
      (!rule.formula2 || parseConditionalOperand(rule.formula2))) {
      setType(rule.type);
      setOperator(rule.operator || 'between');
      setMinimum(rule.formula1);
      setMaximum(rule.formula2 ?? '');
    } else {
      setNotice(t('workbookRuleReadOnly'));
      return;
    }
    setAllowBlank(Boolean(rule.allowBlank));
    setNotice(t('workbookRuleLoaded'));
  });

  const write = (remove: boolean) => action(async () => {
    const target = { sheet: sheet(), range: range().trim() };
    if (!target.sheet || !target.range) throw new Error(t('workbookRuleTargetMissing'));
    if (remove) {
      await props.actions.write({ type: 'delete_data_validation', ...target });
      resetRule();
      setNotice(t('workbookRuleDeleted'));
      return;
    }
    let validation: ValidationRule;
    if (type() === 'list') {
      if (useRange()) {
        const reference = sourceRange().trim().replace(/^=/, '');
        if (!reference) throw new Error(t('workbookRuleSourceMissing'));
        const source = listSourceRange.test(reference) ? { sourceRange: reference } : { sourceName: reference };
        validation = { type: 'list', ...source, allowBlank: allowBlank() };
      } else {
        const values = options().split('\n').map(value => value.trim()).filter(Boolean);
        if (!values.length) throw new Error(t('workbookRuleOptionsMissing'));
        validation = { type: 'list', options: values, allowBlank: allowBlank() };
      }
    } else {
      const first = parseConditionalOperand(minimum());
      const second = hasMaximum() ? parseConditionalOperand(maximum()) : undefined;
      if (!first || (hasMaximum() && !second)) throw new Error(t('workbookConditionalOperandHint'));
      validation = { type: type() as 'whole' | 'decimal', operator: operator(), allowBlank: allowBlank(),
        ...('cell' in first ? { minimumCell: first.cell } : { minimum: first.number }),
        ...(second && ('cell' in second ? { maximumCell: second.cell } : { maximum: second.number })),
      };
    }
    await props.actions.write({ type: 'set_data_validation', ...target, validation });
    setNotice(t('workbookRuleSaved'));
  });

  return <>
    <button type="button" class={quietButtonClass} disabled={props.disabled} onClick={open}>{t('workbookDataValidation')}</button>
    <dialog ref={dialog} aria-labelledby="workbook-validation-title" onCancel={event => { if (busy()) event.preventDefault(); }}
      class="m-auto max-h-[85dvh] w-[min(32rem,calc(100vw-1.5rem))] overflow-auto rounded-lg border border-slate-200 bg-white p-4 shadow-xl backdrop:bg-slate-900/30 sm:p-6">
      <form class="grid gap-3" onSubmit={event => { event.preventDefault(); void write(false); }}>
        <h2 id="workbook-validation-title" class="text-lg font-semibold">{t('workbookDataValidationRules')}</h2>
        <fieldset class="grid gap-3" disabled={busy()}>
          <div class="grid gap-3 sm:grid-cols-2">
            <label class="grid gap-1 text-sm">{t('workbookRuleWorksheet')}
              <select class={field} value={sheet()} onChange={event => setSheet(event.currentTarget.value)}>
                <For each={sheets()}>{name => <option value={name}>{name}</option>}</For>
              </select>
            </label>
            <label class="grid gap-1 text-sm">{t('workbookRuleRange')}
              <input autofocus required class={field} placeholder="A1:A5" value={range()} onInput={event => setRange(event.currentTarget.value)}/>
            </label>
          </div>
          <button type="button" class={buttonClass} onClick={() => void read()}>{t('loadWorkbookRule')}</button>
          <label class="grid gap-1 text-sm">{t('workbookRuleType')}
            <select class={field} value={type()} onChange={event => {
              const value = event.currentTarget.value;
              if (value === 'list' || value === 'whole' || value === 'decimal') setType(value);
            }}>
              <option value="list">{t('workbookRuleList')}</option>
              <option value="whole">{t('workbookRuleInteger')}</option>
              <option value="decimal">{t('workbookRuleDecimal')}</option>
            </select>
          </label>
          <Show when={type() === 'list'}>
            <label class="flex min-h-10 items-center gap-2 text-sm">
              <input type="checkbox" checked={useRange()} onChange={event => setUseRange(event.currentTarget.checked)}/> {t('workbookRuleUseRange')}
            </label>
            <Show when={useRange()}>
              <label class="grid gap-1 text-sm">{t('workbookRuleSourceRange')}
                <input required class={field} value={sourceRange()} onInput={event => setSourceRange(event.currentTarget.value)}/>
              </label>
            </Show>
          </Show>
          <Show when={type() === 'list'} fallback={<>
            <label class="grid gap-1 text-sm">{t('workbookRuleComparison')}
              <select class={field} value={operator()} onChange={event => setOperator(event.currentTarget.value)}>
                <For each={operators}>{([value, label]) => <option value={value}>{t(label)}</option>}</For>
              </select>
            </label>
            <div class="grid gap-3 sm:grid-cols-2">
              <label class="grid gap-1 text-sm">{hasMaximum() ? t('workbookRuleMinimum') : t('workbookRuleValue')}
                <input required class={field} aria-describedby="validation-operand-hint" value={minimum()} onInput={event => setMinimum(event.currentTarget.value)} />
              </label>
              <Show when={hasMaximum()}><label class="grid gap-1 text-sm">{t('workbookRuleMaximum')}
                <input required class={field} aria-describedby="validation-operand-hint" value={maximum()} onInput={event => setMaximum(event.currentTarget.value)} />
              </label></Show>
            </div>
            <p id="validation-operand-hint" class="text-xs text-slate-600">{t('workbookConditionalOperandHint')}</p>
          </>}>
            <Show when={!useRange()}>
              <label class="grid gap-1 text-sm">{t('workbookRuleOptions')}
                <textarea class={field} rows={3} placeholder={t('workbookRuleOptionsHint')} value={options()} onInput={event => setOptions(event.currentTarget.value)}/>
              </label>
            </Show>
          </Show>
          <label class="flex min-h-10 items-center gap-2 text-sm">
            <input type="checkbox" checked={allowBlank()} onChange={event => setAllowBlank(event.currentTarget.checked)} /> {t('workbookRuleAllowBlank')}
          </label>
        </fieldset>
        <Show when={error()}>{text => <p role="alert" class="text-sm text-red-700">{text()}</p>}</Show>
        <Show when={notice()}>{text => <p role="status" class="text-sm text-slate-700">{text()}</p>}</Show>
        <div class="flex flex-wrap justify-end gap-2">
          <button type="button" class={quietButtonClass} disabled={busy()} onClick={() => dialog.close()}>{t('workbookRuleClose')}</button>
          <button type="button" class={buttonClass} disabled={busy()} onClick={() => void write(true)}>{t('workbookRuleDelete')}</button>
          <button type="submit" class={buttonClass} disabled={busy()}>{busy() ? t('workbookRuleBusy') : t('workbookRuleSave')}</button>
        </div>
      </form>
    </dialog>
  </>;
}
