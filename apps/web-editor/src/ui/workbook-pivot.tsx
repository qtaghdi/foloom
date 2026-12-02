import { For, Show, createSignal } from 'solid-js';
import type { ConfigurePivotOperation, CreatePivotOperation, PivotReport, RefreshPivotOperation, TableInfo, WorkbookRange } from '../contracts';
import { t } from '../i18n';
import { buttonClass, quietButtonClass } from './editor-chrome';
import { ruleField, ruleProblem } from './workbook-rule-fields';

export interface PivotActions {
  target(): { sheets: string[]; sheet: string; range: string };
  read(sheet: string, range: string): Promise<{ data: WorkbookRange; revision: number }>;
  create(operation: CreatePivotOperation, revision: number): Promise<void>;
  refresh(operation: RefreshPivotOperation): Promise<void>;
  readPivot(sheet: string): Promise<PivotReport>;
  configure(operation: ConfigurePivotOperation, revision: number): Promise<void>;
}

type PivotMode = 'create' | 'refresh' | 'configure';

const pivotModeLabels = { create: 'workbookPivotCreate', refresh: 'workbookPivotRefresh', configure: 'workbookPivotConfigure' } as const;
const pivotHelpLabels = { create: 'workbookPivotHelp', refresh: 'workbookPivotRefreshHelp', configure: 'workbookPivotConfigureHelp' } as const;
const pivotSavedLabels = { create: 'workbookPivotSaved', refresh: 'workbookPivotRefreshed', configure: 'workbookPivotConfigured' } as const;

export function WorkbookPivot(props: { actions: PivotActions; disabled: boolean }) {
  let dialog!: HTMLDialogElement;
  const [sheets, setSheets] = createSignal<string[]>([]);
  const [sheet, setSheet] = createSignal('');
  const [reportSheet, setReportSheet] = createSignal('');
  const [mode, setMode] = createSignal<PivotMode>('create');
  const [report, setReport] = createSignal<PivotReport>();
  const [range, setRange] = createSignal('');
  const [outputSheet, setOutputSheet] = createSignal('');
  const [sourceTables, setSourceTables] = createSignal<TableInfo[]>([]);
  const [sourceTable, setSourceTable] = createSignal('');
  const [revision, setRevision] = createSignal<number>();
  const [fields, setFields] = createSignal<string[]>([]);
  const [rows, setRows] = createSignal(1);
  const [columns, setColumns] = createSignal(2);
  const [values, setValues] = createSignal(3);
  const [filter, setFilter] = createSignal(0);
  const [aggregate, setAggregate] = createSignal<'sum' | 'count'>('sum');
  const [busy, setBusy] = createSignal(false);
  const [saved, setSaved] = createSignal(false);
  const [error, setError] = createSignal('');

  const resetFields = () => {
    setFields([]);
    setRevision(undefined);
    setReport(undefined);
    setRows(1); setColumns(2); setValues(3); setFilter(0); setAggregate('sum');
  };

  const resetSource = () => {
    resetFields();
    setSourceTables([]);
    setSourceTable('');
  };

  const open = () => {
    const selection = props.actions.target();
    setSheets(selection.sheets);
    setSheet(selection.sheet);
    setReportSheet(selection.sheet);
    setMode('create');
    setOutputSheet(selection.sheets.find(name => name !== selection.sheet) ?? '');
    setRange(selection.range);
    resetSource();
    setSaved(false);
    setError('');
    dialog.showModal();
  };

  const run = async (action: () => Promise<void>) => {
    if (busy() || saved()) return;
    setBusy(true);
    setError('');
    try { await action(); }
    catch (cause) { setError(ruleProblem(cause)); }
    finally { setBusy(false); }
  };

  const loadFields = (source: WorkbookRange, current: number) => {
    const headers = source.rows[0]?.map(cell => cell.value || cell.address) ?? [];
    if (headers.length < 3) throw new Error(t('workbookPivotSource'));
    setFields(headers);
    setRevision(current);
  };

  const read = () => run(async () => {
    resetSource();
    if (mode() === 'configure') {
      const loaded = await props.actions.readPivot(reportSheet());
      setReport(loaded);
      setRows(loaded.pivot.rows);
      setColumns(loaded.pivot.columns);
      setValues(loaded.pivot.values);
      setFilter(loaded.pivot.filter ?? 0);
      setAggregate(loaded.pivot.aggregate);
      setFields(loaded.fields);
      setRevision(loaded.revision);
      return;
    }
    const { data: source, revision: current } = await props.actions.read(sheet(), range().trim());
    const tables = source.tables ?? [];
    setSourceTables(tables);
    if ((source.rows[0]?.length ?? 0) < 3 && tables.length) {
      const only = tables.length === 1 ? tables[0] : undefined;
      if (only) await selectTable(only.name);
      return;
    }
    loadFields(source, current);
  });

  const selectTable = async (name: string) => {
    resetFields();
    setSourceTable(name);
    const selected = sourceTables().find(table => table.name === name);
    const { data: source, revision: current } = await props.actions.read(sheet(), selected?.range ?? range().trim());
    if (name && !source.tables?.some(table => table.name === name && table.range === selected?.range)) {
      throw new Error(t('workbookPivotTableChanged'));
    }
    loadFields(source, current);
  };

  const fieldSelect = (label: string, value: () => number, update: (field: number) => void, optional = false) =>
    <label class="grid gap-1 text-sm">{label}
      <select class={ruleField} value={value()} onChange={event => update(Number(event.currentTarget.value))}>
        <Show when={optional}><option value="0">{t('workbookPivotNoFilter')}</option></Show>
        <For each={fields()}>{(name, i) => <option value={i() + 1}>{name}</option>}</For>
      </select>
    </label>;

  const apply = () => run(async () => {
    if (mode() === 'refresh') {
      if (!reportSheet()) return;
      await props.actions.refresh({ type: 'refresh_pivot', sheet: reportSheet() });
      setSaved(true);
      return;
    }
    const expected = revision();
    if (expected === undefined || fields().length === 0) return;
    const pivot = { rows: rows(), columns: columns(), values: values(), filter: filter(), aggregate: aggregate() };
    if (mode() === 'configure') {
      await props.actions.configure({ type: 'configure_pivot', sheet: reportSheet(), pivot }, expected);
    } else {
      const source = sourceTable() ? { tableName: sourceTable() } : { range: range().trim() };
      await props.actions.create({ type: 'create_pivot', sheet: sheet(), ...source, pivot: { ...pivot, outputSheet: outputSheet() } }, expected);
    }
    setSaved(true);
  });

  return <>
    <button type="button" class={quietButtonClass} disabled={props.disabled} onClick={open}>{t('workbookPivotCreate')}</button>
    <dialog ref={dialog} aria-labelledby="workbook-pivot-title" onCancel={event => { if (busy()) event.preventDefault(); }}
      class="m-auto max-h-[85dvh] w-[min(32rem,calc(100vw-1.5rem))] overflow-auto rounded-lg border border-slate-200 bg-white p-4 shadow-xl backdrop:bg-slate-900/30 sm:p-6">
      <form class="grid gap-3" onSubmit={event => { event.preventDefault(); void apply(); }}>
        <h2 id="workbook-pivot-title" class="text-lg font-semibold">{t('workbookPivotCreate')}</h2>
        <p class="text-sm text-slate-700">{t(pivotHelpLabels[mode()])}</p>
        <label class="grid gap-1 text-sm">{t('workbookPivotAction')}
          <select class={ruleField} disabled={busy() || saved()} value={mode()} onChange={event => {
            setMode(event.currentTarget.value as PivotMode);
            resetSource();
            setError('');
          }}>
            <option value="create">{t('workbookPivotCreate')}</option>
            <option value="refresh">{t('workbookPivotRefresh')}</option>
            <option value="configure">{t('workbookPivotConfigure')}</option>
          </select>
        </label>
        <fieldset class="grid gap-3 sm:grid-cols-2" disabled={busy() || saved()}>
          <Show when={mode() === 'create'} fallback={
            <label class="grid gap-1 text-sm">{t('workbookPivotOutput')}
              <select class={ruleField} required value={reportSheet()} onChange={event => {
                setReportSheet(event.currentTarget.value);
                resetFields();
              }}>
                <For each={sheets()}>{name => <option value={name}>{name}</option>}</For>
              </select>
            </label>
          }>
            <label class="grid gap-1 text-sm">{t('workbookRuleWorksheet')}
              <select class={ruleField} value={sheet()} onChange={event => { setSheet(event.currentTarget.value); resetSource(); setOutputSheet(sheets().find(name => name !== sheet()) ?? ''); }}>
                <For each={sheets()}>{name => <option value={name}>{name}</option>}</For>
              </select>
            </label>
            <label class="grid gap-1 text-sm">{t('workbookRuleRange')}
              <input autofocus required class={ruleField} value={range()} onInput={event => { setRange(event.currentTarget.value); resetSource(); }}/>
            </label>
            <label class="grid gap-1 text-sm">{t('workbookPivotOutput')}
              <select class={ruleField} value={outputSheet()} onChange={event => setOutputSheet(event.currentTarget.value)}>
                <For each={sheets().filter(name => name !== sheet())}>{name => <option value={name}>{name}</option>}</For>
              </select>
            </label>
          </Show>
          <Show when={mode() !== 'refresh'}>
            <button type="button" class={buttonClass} onClick={() => void read()}>{t('workbookPivotLoad')}</button>
            <Show when={mode() === 'create' && sourceTables().length}>
              <label class="grid gap-1 text-sm">{t('workbookPivotSourceKind')}
                <select class={ruleField} value={sourceTable()} onChange={event => {
                  const name = event.currentTarget.value;
                  void run(() => selectTable(name));
                }}>
                  <option value="">{t('workbookPivotFixedRange')}</option>
                  <For each={sourceTables()}>{table => <option value={table.name}>{table.name} ({table.range})</option>}</For>
                </select>
              </label>
            </Show>
            <Show when={report()}>{loaded => <p class="self-center break-words text-sm text-slate-700">
              {loaded().sourceTable ? t('workbookPivotTableSource', { name: loaded().sourceTable ?? '', sheet: loaded().sourceSheet, range: loaded().sourceRange }) :
                t('workbookPivotOriginalSource', { sheet: loaded().sourceSheet, range: loaded().sourceRange })}
            </p>}</Show>
            <Show when={fields().length > 0}>
              {fieldSelect(t('workbookPivotRows'), rows, setRows)}
              {fieldSelect(t('workbookPivotColumns'), columns, setColumns)}
              {fieldSelect(t('workbookPivotValues'), values, setValues)}
              {fieldSelect(t('workbookPivotFilter'), filter, setFilter, true)}
              <label class="grid gap-1 text-sm">{t('workbookPivotAggregate')}
                <select class={ruleField} value={aggregate()} onChange={event => setAggregate(event.currentTarget.value === 'count' ? 'count' : 'sum')}>
                  <option value="sum">{t('workbookPivotSum')}</option>
                  <option value="count">{t('workbookPivotCount')}</option>
                </select>
              </label>
            </Show>
          </Show>
        </fieldset>
        <Show when={error()}>{message => <p role="alert" class="text-sm text-red-700">{message()}</p>}</Show>
        <Show when={saved()}><p role="status" class="text-sm">{t(pivotSavedLabels[mode()])}</p></Show>
        <div class="flex flex-wrap justify-end gap-2">
          <button type="button" class={quietButtonClass} disabled={busy()} onClick={() => dialog.close()}>{t('workbookRuleClose')}</button>
          <button type="submit" class={buttonClass} disabled={busy() || saved() || (mode() === 'create' ? !outputSheet() : !reportSheet()) || (mode() !== 'refresh' && !fields().length)}>
            {t(pivotModeLabels[mode()])}
          </button>
        </div>
      </form>
    </dialog>
  </>;
}
