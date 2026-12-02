import { For, Show, createSignal } from 'solid-js';
import type { WorkbookChartOperation, SheetChart } from '../contracts';
import { t } from '../i18n';
import { buttonClass, quietButtonClass } from './editor-chrome';
import { ruleField, ruleProblem } from './workbook-rule-fields';

export interface WorkbookChartActions {
  target(): { sheets: string[]; sheet: string; range: string };
  read(sheet: string): Promise<{ charts: SheetChart[]; revision: number }>;
  write(operation: WorkbookChartOperation, expectedRevision?: number): Promise<void>;
}

function cellAddress(column: number, row: number): string {
  let letters = '';
  for (let number = column + 1; number > 0; number = Math.floor((number - 1) / 26)) {
    letters = String.fromCharCode(65 + (number - 1) % 26) + letters;
  }
  return letters + String(row + 1);
}

export function WorkbookChart(props: { actions: WorkbookChartActions; disabled: boolean }) {
  let dialog!: HTMLDialogElement;
  const [sheets, setSheets] = createSignal<string[]>([]);
  const [sheet, setSheet] = createSignal('');
  const [anchor, setAnchor] = createSignal('');
  const [title, setTitle] = createSignal('');
  const [kind, setKind] = createSignal<'col' | 'line' | 'pie'>('col');
  const [mode, setMode] = createSignal<'add' | 'edit'>('add');
  const [nameCell, setNameCell] = createSignal('');
  const [categoryRange, setCategoryRange] = createSignal('');
  const [valueRange, setValueRange] = createSignal('');
  const [existingID, setExistingID] = createSignal('');
  const [loaded, setLoaded] = createSignal<{ charts: SheetChart[]; revision: number }>();
  const [busy, setBusy] = createSignal(false);
  const [saved, setSaved] = createSignal(false);
  const [error, setError] = createSignal('');
  const editable = () => (loaded()?.charts ?? []).flatMap(chart => chart.series.flatMap(series =>
    series.sourceIndex === undefined ? [] : [{ chart, series, index: series.sourceIndex, key: `${chart.id}:${series.sourceIndex}` }]));
  const selected = () => editable().find(item => item.key === existingID());
  const pick = (key: string) => {
    setExistingID(key);
    setCategoryRange(selected()?.series.categoryRange ?? '');
    setValueRange(selected()?.series.valueRange ?? '');
  };
  const load = async () => {
    setLoaded(undefined);
    pick('');
    setBusy(true);
    setError('');
    try {
      setLoaded(await props.actions.read(sheet()));
      pick(editable()[0]?.key ?? '');
    } catch (cause) {
      setError(ruleProblem(cause));
    } finally {
      setBusy(false);
    }
  };
  const open = () => {
    const target = props.actions.target();
    setMode('add');
    setSheets(target.sheets);
    setSheet(target.sheet);
    setAnchor(target.range.split(':')[0] || 'A1');
    setTitle('');
    setKind('col');
    setNameCell('');
    setCategoryRange('');
    setValueRange('');
    setSaved(false);
    setError('');
    setLoaded(undefined);
    dialog.showModal();
  };
  const submit = async () => {
    if (busy() || saved()) return;
    const existing = selected();
    const source = { categoryRange: categoryRange().trim(), valueRange: valueRange().trim() };
    setBusy(true);
    setError('');
    try {
      if (mode() === 'edit') {
        if (!existing || !loaded()) return;
        await props.actions.write({ type: 'set_chart_series', sheet: sheet(), cell: cellAddress(existing.chart.column, existing.chart.row),
          objectId: existing.chart.id, chartSeriesIndex: existing.index, chart: { series: [source] } }, loaded()?.revision);
      } else {
        await props.actions.write({ type: 'add_chart', sheet: sheet(), cell: anchor().trim(), title: title().trim(),
          chart: { kind: kind(), series: [{ ...source, nameCell: nameCell().trim() || undefined }] } });
      }
      setSaved(true);
    } catch (cause) {
      setError(ruleProblem(cause));
    } finally {
      setBusy(false);
    }
  };
  return <>
    <button type="button" class={quietButtonClass} disabled={props.disabled} onClick={open}>{t('workbookChart')}</button>
    <dialog ref={dialog} aria-labelledby="workbook-chart-title" onCancel={event => { if (busy()) event.preventDefault(); }}
      class="m-auto max-h-[85dvh] w-[min(35rem,calc(100vw-1.5rem))] overflow-auto rounded-lg border border-slate-200 bg-white p-4 shadow-xl backdrop:bg-slate-900/30 sm:p-6">
      <form class="grid gap-3" onSubmit={event => { event.preventDefault(); void submit(); }}>
        <h2 id="workbook-chart-title" class="text-lg font-semibold">{t('workbookChart')}</h2>
        <p class="text-sm text-slate-700">{t('workbookChartHelp')}</p>
        <fieldset class="grid gap-3 sm:grid-cols-2" disabled={busy() || saved()}>
          <label class="grid gap-1 text-sm">{t('workbookChartAction')}
            <select class={ruleField} value={mode()} autofocus onChange={event => {
              const next = event.currentTarget.value === 'edit' ? 'edit' : 'add';
              setMode(next);
              setError('');
              if (next === 'edit') void load(); else pick('');
            }}>
              <option value="add">{t('workbookChartAdd')}</option>
              <option value="edit">{t('workbookChartEdit')}</option>
            </select>
          </label>
          <label class="grid gap-1 text-sm">{t('workbookRuleWorksheet')}
            <select class={ruleField} value={sheet()} onChange={event => {
              setSheet(event.currentTarget.value);
              if (mode() === 'edit') void load();
            }}>
              <For each={sheets()}>{value => <option value={value}>{value}</option>}</For>
            </select>
          </label>
          <Show when={mode() === 'add'} fallback={
            <label class="grid gap-1 text-sm sm:col-span-2">{t('workbookChartSeries')}
              <select class={ruleField} required value={existingID()} onChange={event => pick(event.currentTarget.value)}>
                <Show when={editable().length === 0}><option value="">{t('workbookChartUnavailable')}</option></Show>
                <For each={editable()}>{item => <option value={item.key}>
                  {item.chart.title || cellAddress(item.chart.column, item.chart.row)} · {item.series.name || item.index}
                </option>}</For>
              </select>
            </label>
          }>
            <label class="grid gap-1 text-sm">{t('workbookPictureCell')}
              <input class={ruleField} required value={anchor()} onInput={event => setAnchor(event.currentTarget.value)}/>
            </label>
            <label class="grid gap-1 text-sm">{t('workbookChartKind')}
              <select class={ruleField} value={kind()} onChange={event => {
                const value = event.currentTarget.value;
                setKind(value === 'line' || value === 'pie' ? value : 'col');
              }}>
                <option value="col">{t('workbookChartColumn')}</option>
                <option value="line">{t('workbookChartLine')}</option>
                <option value="pie">{t('workbookChartPie')}</option>
              </select>
            </label>
            <label class="grid gap-1 text-sm">{t('workbookChartTitle')}
              <input class={ruleField} maxLength={256} value={title()} onInput={event => setTitle(event.currentTarget.value)}/>
            </label>
            <label class="grid gap-1 text-sm">{t('workbookChartNameCell')}
              <input class={ruleField} value={nameCell()} onInput={event => setNameCell(event.currentTarget.value)}/>
            </label>
          </Show>
          <label class="grid gap-1 text-sm">{t('workbookChartCategoryRange')}
            <input class={ruleField} required placeholder="A2:A5" value={categoryRange()} onInput={event => setCategoryRange(event.currentTarget.value)}/>
          </label>
          <label class="grid gap-1 text-sm">{t('workbookChartValueRange')}
            <input class={ruleField} required placeholder="B2:B5" value={valueRange()} onInput={event => setValueRange(event.currentTarget.value)}/>
          </label>
        </fieldset>
        <Show when={error()}>{message => <p role="alert" class="text-sm text-red-700">{message()}</p>}</Show>
        <Show when={saved()}><p role="status" class="text-sm">{t('workbookChartSaved')}</p></Show>
        <div class="flex flex-wrap justify-end gap-2">
          <button type="button" class={quietButtonClass} disabled={busy()} onClick={() => dialog.close()}>{t('workbookRuleClose')}</button>
          <button type="submit" class={buttonClass} disabled={busy() || saved() || mode() === 'edit' && !selected()}>
            {t(busy() ? 'workbookRuleBusy' : mode() === 'add' ? 'workbookChartAdd' : 'workbookChartEdit')}
          </button>
        </div>
      </form>
    </dialog>
  </>;
}
