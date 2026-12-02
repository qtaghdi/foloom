import { For, Show, createSignal } from 'solid-js';
import type { TableFilterOperation, TableManagementOperation, TableInfo, WorkbookRange } from '../contracts';
import { t } from '../i18n';
import { buttonClass, quietButtonClass } from './editor-chrome';
import { ruleField, ruleProblem } from './workbook-rule-fields';

export interface TableFilterActions {
  target(): { sheets: string[]; sheet: string; range: string };
  read(sheet: string, range: string): Promise<{ data: WorkbookRange; revision: number }>;
  write(operation: TableFilterOperation | TableManagementOperation, revision: number): Promise<void>;
}

export function WorkbookTableFilter(props: { actions: TableFilterActions; disabled: boolean }) {
  let dialog!: HTMLDialogElement;
  const [sheets, setSheets] = createSignal<string[]>([]);
  const [sheet, setSheet] = createSignal('');
  const [range, setRange] = createSignal('');
  const [tables, setTables] = createSignal<TableInfo[]>([]);
  const [tableName, setTableName] = createSignal('');
  const [revision, setRevision] = createSignal<number>();
  const [tableData, setTableData] = createSignal<WorkbookRange>();
  const [column, setColumn] = createSignal(1);
  const [newRange, setNewRange] = createSignal('');
  const [descending, setDescending] = createSignal(false);
  const [checked, setChecked] = createSignal<string[]>([]);
  const [busy, setBusy] = createSignal(false);
  const [status, setStatus] = createSignal('');
  const [error, setError] = createSignal('');

  const selectedTable = () => tables().find(table => table.name === tableName());
  const choices = () => {
    const byValue = new Map<string, string>();
    for (const row of tableData()?.rows.slice(1) ?? []) {
      const cell = row[column() - 1];
      const text = cell?.value;
      if (text && text.trim() === text && !cell.formula) byValue.set(text.toUpperCase(), text);
    }
    return [...byValue.values()];
  };

  const run = async (action: () => Promise<void>) => {
    if (busy()) return;
    setBusy(true);
    setStatus('');
    setError('');
    try { await action(); }
    catch (cause) { setError(ruleProblem(cause)); }
    finally { setBusy(false); }
  };

  const reset = () => {
    setTables([]);
    setTableData(undefined);
    setTableName('');
    setColumn(1);
    setChecked([]);
    setStatus('');
    setError('');
  };

  const open = () => {
    const selection = props.actions.target();
    setSheets(selection.sheets);
    setSheet(selection.sheet);
    setRange(selection.range);
    reset();
    dialog.showModal();
  };

  const selectTable = async (name: string) => {
    const table = tables().find(candidate => candidate.name === name);
    if (!table) return;
    setTableData(undefined);
    setTableName(name);
    const { data: read, revision: currentRevision } = await props.actions.read(sheet(), table.range);
    const current = read.tables?.find(candidate => candidate.name === name && candidate.filterable);
    if (!current) throw new Error(t('workbookTableFilterMissing'));
    setTables(existing => existing.map(candidate => candidate.name === name ? current : candidate));
    setColumn(current.filter?.column ?? 1);
    setChecked(current.filter?.values.map(value => value.toUpperCase()) ?? []);
    setTableData(read);
    setRevision(currentRevision);
    setNewRange(current.range);
  };

  const load = () => run(async () => {
    const found = (await props.actions.read(sheet(), range())).data.tables?.filter(table => table.filterable) ?? [];
    setTables(found);
    if (found[0]) await selectTable(found[0].name);
    else {
      setTableData(undefined);
      setStatus(t('workbookTableFilterMissing'));
    }
  });

  const save = (clear: boolean) => run(async () => {
    const table = selectedTable();
    const expected = revision();
    if (!table || expected === undefined) return;
    const base = { sheet: sheet(), tableName: table.name };
    const values = choices().filter(value => checked().includes(value.toUpperCase()));
    if (clear) await props.actions.write({ type: 'clear_table_filter', ...base }, expected);
    else await props.actions.write({ type: 'set_table_filter', ...base, tableFilter: { column: column(), values } }, expected);
    await selectTable(table.name);
    setStatus(t(clear ? 'workbookTableFilterCleared' : 'workbookTableFilterSaved'));
  });

  const manage = (action: 'sort_table' | 'resize_table') => run(async () => {
    const table = selectedTable();
    const expected = revision();
    if (!table || expected === undefined) return;
    const base = { sheet: sheet(), tableName: table.name };
    const range = newRange().trim();
    if (action === 'resize_table') {
      await props.actions.write({ type: action, ...base, range }, expected);
      setTables(existing => existing.map(candidate => candidate.name === table.name ? { ...candidate, range } : candidate));
    } else {
      await props.actions.write({ type: action, ...base, tableSort: { column: column(), descending: descending() } }, expected);
    }
    await selectTable(table.name);
    setStatus(t('workbookTableChanged'));
  });

  return <>
    <button type="button" class={quietButtonClass} disabled={props.disabled} onClick={open}>{t('workbookTableFilterTitle')}</button>
    <dialog ref={dialog} aria-labelledby="workbook-table-filter-title" onCancel={event => { if (busy()) event.preventDefault(); }}
      class="m-auto max-h-[85dvh] w-[min(32rem,calc(100vw-1.5rem))] overflow-auto rounded-lg border border-slate-200 bg-white p-4 shadow-xl backdrop:bg-slate-900/30 sm:p-6">
      <form class="grid gap-3" onSubmit={event => { event.preventDefault(); void save(false); }}>
        <h2 id="workbook-table-filter-title" class="text-lg font-semibold">{t('workbookTableFilterTitle')}</h2>
        <fieldset class="grid gap-3" disabled={busy()}>
          <div class="grid gap-3 sm:grid-cols-2">
            <label class="grid gap-1 text-sm">{t('workbookRuleWorksheet')}
              <select class={ruleField} value={sheet()} onChange={event => { setSheet(event.currentTarget.value); reset(); }}>
                <For each={sheets()}>{item => <option value={item}>{item}</option>}</For>
              </select>
            </label>
            <label class="grid gap-1 text-sm">{t('workbookRuleRange')}
              <input autofocus required class={ruleField} value={range()} onInput={event => { setRange(event.currentTarget.value); reset(); }}/>
            </label>
          </div>
          <button type="button" class={buttonClass} onClick={() => void load()}>{t('workbookTableLoadFilters')}</button>
          <Show when={tableData()}>
            <label class="grid gap-1 text-sm">{t('workbookTableName')}
              <select class={ruleField} value={tableName()} onChange={event => { const value = event.currentTarget.value; void run(() => selectTable(value)); }}>
                <For each={tables()}>{table => <option value={table.name}>{table.name}</option>}</For>
              </select>
            </label>
            <label class="grid gap-1 text-sm">{t('workbookTableFilterColumn')}
              <select class={ruleField} value={column()} onChange={event => { setColumn(Number(event.currentTarget.value)); setChecked([]); }}>
                <For each={tableData()?.rows[0]}>{(cell, index) => <option value={index() + 1}>{cell.value || cell.address}</option>}</For>
              </select>
            </label>
            <fieldset class="grid gap-2 rounded border border-slate-200 p-3 sm:grid-cols-2" disabled={Boolean(selectedTable()?.filter)}>
              <label class="grid gap-1 text-sm">{t('workbookTableSortOrder')}
                <select class={ruleField} value={descending() ? 'descending' : 'ascending'} onChange={event => setDescending(event.currentTarget.value === 'descending')}>
                  <option value="ascending">{t('workbookTableSortAscending')}</option>
                  <option value="descending">{t('workbookTableSortDescending')}</option>
                </select>
              </label>
              <button type="button" class={`${buttonClass} self-end`} onClick={() => void manage('sort_table')}>{t('workbookTableSort')}</button>
              <label class="grid gap-1 text-sm">{t('workbookTableResizeRange')}
                <input class={ruleField} value={newRange()} onInput={event => setNewRange(event.currentTarget.value)}/>
              </label>
              <button type="button" class={`${buttonClass} self-end`} disabled={!newRange().trim() || newRange().trim() === selectedTable()?.range}
                onClick={() => void manage('resize_table')}>{t('workbookTableResize')}</button>
            </fieldset>
            <fieldset class="max-h-36 overflow-auto rounded border border-slate-200 px-3">
              <legend class="text-sm">{t('workbookTableFilterValues')}</legend>
              <For each={choices()}>{value => {
                const key = value.toUpperCase();
                return <label class="flex min-h-9 items-center gap-2 text-sm">
                  <input type="checkbox" checked={checked().includes(key)} onChange={event => {
                    const isChecked = event.currentTarget.checked;
                    setChecked(existing => isChecked ? [...existing, key] : existing.filter(item => item !== key));
                  }}/>{value}
                </label>;
              }}</For>
            </fieldset>
          </Show>
        </fieldset>
        <Show when={error()}>{text => <p role="alert" class="text-sm text-red-700">{text()}</p>}</Show>
        <Show when={status()}>{text => <p role="status" class="text-sm text-slate-700">{text()}</p>}</Show>
        <div class="flex flex-wrap justify-end gap-2">
          <button type="button" class={quietButtonClass} disabled={busy()} onClick={() => dialog.close()}>{t('workbookRuleClose')}</button>
          <button type="button" class={buttonClass} disabled={busy() || !selectedTable()?.filter} onClick={() => void save(true)}>{t('workbookTableFilterClear')}</button>
          <button type="submit" class={buttonClass} disabled={busy() || !tableData() || checked().length === 0}>{t('workbookTableFilterApply')}</button>
        </div>
      </form>
    </dialog>
  </>;
}
