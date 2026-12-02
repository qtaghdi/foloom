import { For, Show, createSignal } from 'solid-js';
import type { ConditionalOperation, ConditionalRule, EditableConditionalRule } from '../contracts';
import { t } from '../i18n';
import { parseConditionalOperand } from '../spreadsheet/conditional-operands';
import { buttonClass, quietButtonClass } from './editor-chrome';
import { canonicalRuleRange, ruleField, ruleOperators, ruleProblem } from './workbook-rule-fields';

export interface ConditionalActions {
  target(): { sheets: string[]; sheet: string; range: string };
  read(sheet: string, range: string): Promise<EditableConditionalRule[]>;
  write(operation: ConditionalOperation): Promise<void>;
}

export function WorkbookConditional(props: { actions: ConditionalActions; disabled: boolean }) {
  let dialog!: HTMLDialogElement;
  const [sheets, setSheets] = createSignal<string[]>([]);
  const [sheet, setSheet] = createSignal('');
  const [range, setRange] = createSignal('');
  const [rules, setRules] = createSignal<EditableConditionalRule[]>([]);
  const [selected, setSelected] = createSignal<number>();
  const [priority, setPriority] = createSignal('');
  const [operator, setOperator] = createSignal('greaterThan');
  const [minimum, setMinimum] = createSignal('');
  const [maximum, setMaximum] = createSignal('');
  const [fill, setFill] = createSignal('#D8EFE7');
  const [busy, setBusy] = createSignal(false);
  const [notice, setNotice] = createSignal('');
  const [error, setError] = createSignal('');
  const hasMaximum = () => operator() === 'between' || operator() === 'notBetween';

  const choose = (value?: number) => {
    const rule = rules().find(candidate => candidate.existingPriority === value);
    setSelected(rule?.existingPriority);
    setPriority('');
    setOperator(rule?.operator ?? 'greaterThan');
    setMinimum(String(rule?.minimumCell ?? rule?.minimum ?? ''));
    setMaximum(String(rule?.maximumCell ?? rule?.maximum ?? ''));
    setFill(rule?.fill ?? '#D8EFE7');
  };

  const resetTarget = () => {
    choose();
    setRules([]);
    setNotice('');
    setError('');
  };

  const open = () => {
    const target = props.actions.target();
    setSheets(target.sheets);
    setSheet(target.sheet);
    setRange(target.range);
    resetTarget();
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

  const load = async () => {
    const target = canonicalRuleRange(range());
    const matching = (await props.actions.read(sheet(), range())).filter(rule => canonicalRuleRange(rule.range) === target);
    matching.sort((a, b) => a.existingPriority - b.existingPriority);
    setRules(matching);
    choose(matching[0]?.existingPriority);
    return matching.length > 0;
  };

  const write = (remove: boolean) => action(async () => {
    const target = { sheet: sheet(), range: range().trim() };
    if (!target.sheet || !target.range) throw new Error(t('workbookRuleTargetMissing'));
    const existing = selected();
    if (remove) {
      if (existing === undefined) throw new Error(t('workbookRuleSelectDelete'));
      await props.actions.write({ type: 'delete_conditional_format', ...target, rulePriority: existing });
    } else {
      const first = parseConditionalOperand(minimum());
      const second = hasMaximum() ? parseConditionalOperand(maximum()) : undefined;
      if (!first || (hasMaximum() && !second)) throw new Error(t('workbookConditionalOperandHint'));
      const conditional: ConditionalRule = { operator: operator(), fill: fill(),
        ...('cell' in first ? { minimumCell: first.cell } : { minimum: first.number }),
        ...(second && ('cell' in second ? { maximumCell: second.cell } : { maximum: second.number })),
      };
      if (priority().trim()) conditional.priority = Number(priority());
      await props.actions.write({ type: 'set_conditional_format', ...target, rulePriority: existing, conditional });
    }
    // Loading is user-directed. Avoid turning a committed write into a visible
    // failure if another editor changes the workbook before a second read.
    resetTarget();
    setNotice(t(remove ? 'workbookRuleDeleted' : 'workbookRuleSaved'));
  });

  return <>
    <button type="button" class={quietButtonClass} disabled={props.disabled} onClick={open}>{t('workbookConditionalFormatting')}</button>
    <dialog ref={dialog} aria-labelledby="workbook-conditional-title" onCancel={event => { if (busy()) event.preventDefault(); }}
      class="m-auto max-h-[85dvh] w-[min(32rem,calc(100vw-1.5rem))] overflow-auto rounded-lg border border-slate-200 bg-white p-4 shadow-xl backdrop:bg-slate-900/30 sm:p-6">
      <form class="grid gap-3" onSubmit={event => { event.preventDefault(); void write(false); }}>
        <h2 id="workbook-conditional-title" class="text-lg font-semibold">{t('workbookConditionalRules')}</h2>
        <fieldset class="grid gap-3" disabled={busy()}>
          <div class="grid gap-3 sm:grid-cols-2">
            <label class="grid gap-1 text-sm">{t('workbookRuleWorksheet')}
              <select class={ruleField} value={sheet()} onChange={event => { setSheet(event.currentTarget.value); resetTarget(); }}>
                <For each={sheets()}>{name => <option value={name}>{name}</option>}</For>
              </select>
            </label>
            <label class="grid gap-1 text-sm">{t('workbookRuleRange')}
              <input autofocus required class={ruleField} placeholder="A1:A5" value={range()} onInput={event => { setRange(event.currentTarget.value); resetTarget(); }}/>
            </label>
          </div>
          <button type="button" class={buttonClass} onClick={() => void action(async () => { setNotice(t(await load() ? 'workbookRuleLoaded' : 'workbookRuleNoSupported')); })}>{t('loadWorkbookRule')}</button>
          <Show when={rules().length > 0}>
            <label class="grid gap-1 text-sm">{t('workbookRuleExisting')}
              <select class={ruleField} value={selected() ?? ''} onChange={event => choose(Number(event.currentTarget.value) || undefined)}>
                <option value="">{t('workbookRuleNew')}</option>
                <For each={rules()}>{rule => <option value={rule.existingPriority}>{t('workbookRuleSelected', { priority: rule.existingPriority })}</option>}</For>
              </select>
            </label>
          </Show>
          <label class="grid gap-1 text-sm">{t('workbookRuleComparison')}
            <select class={ruleField} value={operator()} onChange={event => setOperator(event.currentTarget.value)}>
              <For each={ruleOperators}>{([value, label]) => <option value={value}>{t(label)}</option>}</For>
            </select>
          </label>
          <div class="grid gap-3 sm:grid-cols-2">
            <label class="grid gap-1 text-sm">{t(hasMaximum() ? 'workbookRuleMinimum' : 'workbookRuleValue')}
              <input required class={ruleField} aria-describedby="conditional-operand-hint" value={minimum()} onInput={event => setMinimum(event.currentTarget.value)}/>
            </label>
            <Show when={hasMaximum()}><label class="grid gap-1 text-sm">{t('workbookRuleMaximum')}
              <input required class={ruleField} aria-describedby="conditional-operand-hint" value={maximum()} onInput={event => setMaximum(event.currentTarget.value)}/>
            </label></Show>
          </div>
          <p id="conditional-operand-hint" class="text-xs text-slate-600">{t('workbookConditionalOperandHint')}</p>
          <div class="grid gap-3 sm:grid-cols-2">
            <label class="grid gap-1 text-sm">{t('workbookRuleFill')}
              <input type="color" class={ruleField} value={fill()} onInput={event => setFill(event.currentTarget.value)}/>
            </label>
            <label class="grid gap-1 text-sm">{t('workbookRulePriority')}
              <input type="number" min="1" max="2147483647" class={ruleField} aria-describedby="conditional-priority-hint" placeholder={selected()?.toString() ?? ''} value={priority()} onInput={event => setPriority(event.currentTarget.value)}/>
            </label>
          </div>
          <p id="conditional-priority-hint" class="text-xs text-slate-600">{t('workbookRulePriorityHint')}</p>
        </fieldset>
        <Show when={error()}>{text => <p role="alert" class="text-sm text-red-700">{text()}</p>}</Show>
        <Show when={notice()}>{text => <p role="status" class="text-sm text-slate-700">{text()}</p>}</Show>
        <div class="flex flex-wrap justify-end gap-2">
          <button type="button" class={quietButtonClass} disabled={busy()} onClick={() => dialog.close()}>{t('workbookRuleClose')}</button>
          <button type="button" class={buttonClass} disabled={busy() || selected() === undefined} onClick={() => void write(true)}>{t('workbookRuleDelete')}</button>
          <button type="submit" class={buttonClass} disabled={busy()}>{t(busy() ? 'workbookRuleBusy' : 'workbookRuleSave')}</button>
        </div>
      </form>
    </dialog>
  </>;
}
