import { For, Show, createSignal } from 'solid-js';
import type { DataValidation, ValidationOperation, ValidationRule } from '../contracts';
import { buttonClass, quietButtonClass } from './editor-chrome';

export interface ValidationActions {
  target(): { sheets: string[]; sheet: string; range: string };
  read(sheet: string, range: string): Promise<DataValidation[]>;
  write(operation: ValidationOperation): Promise<void>;
}

const operators = [
  ['between', '사이'], ['notBetween', '사이 밖'],
  ['equal', '같음'], ['notEqual', '다름'], ['greaterThan', '초과'],
  ['greaterThanOrEqual', '이상'], ['lessThan', '미만'], ['lessThanOrEqual', '이하'],
] as const;
const field = 'block w-full min-h-10 rounded-md border border-slate-300 px-2 py-1.5 text-sm text-slate-900';

function canonicalRange(range: string) {
  const [start, end] = range.replaceAll('$', '').trim().toUpperCase().split(':');
  return end && end !== start ? `${start}:${end}` : start;
}

export function WorkbookValidation(props: { actions: ValidationActions; disabled: boolean }) {
  let dialog!: HTMLDialogElement;
  const [sheets, setSheets] = createSignal<string[]>([]);
  const [sheet, setSheet] = createSignal('');
  const [range, setRange] = createSignal('A1');
  const [type, setType] = createSignal<ValidationRule['type']>('list');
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
    catch (cause) { setError(cause instanceof Error ? cause.message : String(cause)); }
    finally { setBusy(false); }
  };

  const read = () => action(async () => {
    const rules = await props.actions.read(sheet(), range());
    const target = canonicalRange(range());
    const matching = rules.filter(rule => canonicalRange(rule.range) === target);
    if (matching.length !== 1) {
      setNotice(rules.length ? '겹치는 규칙이 있습니다. 수정하려면 저장된 범위 전체를 입력하세요.' : '이 범위에 저장된 규칙이 없습니다.');
      return;
    }
    const rule = matching[0]!;
    if (rule.type === 'list' && rule.formula1?.startsWith('"') && rule.formula1?.endsWith('"')) {
      setType('list');
      setOptions(rule.formula1.slice(1, -1).split(',').join('\n'));
    } else if ((rule.type === 'whole' || rule.type === 'decimal') && rule.formula1 &&
      Number.isFinite(Number(rule.formula1)) && (!rule.formula2 || Number.isFinite(Number(rule.formula2)))) {
      setType(rule.type);
      setOperator(rule.operator || 'between');
      setMinimum(rule.formula1);
      setMaximum(rule.formula2 ?? '');
    } else {
      setNotice('이 규칙은 읽기 전용입니다.');
      return;
    }
    setAllowBlank(Boolean(rule.allowBlank));
    setNotice('현재 규칙을 불러왔습니다.');
  });

  const write = (remove: boolean) => action(async () => {
    const target = { sheet: sheet(), range: range().trim() };
    if (!target.sheet || !target.range) throw new Error('워크시트와 범위를 입력하세요.');
    if (remove) {
      await props.actions.write({ type: 'delete_data_validation', ...target });
      resetRule();
      setNotice('규칙을 삭제했습니다.');
      return;
    }
    let validation: ValidationRule;
    if (type() === 'list') {
      validation = { type: 'list', options: options().split('\n').map(value => value.trim()).filter(Boolean), allowBlank: allowBlank() };
      if (!validation.options.length) throw new Error('목록 값을 한 줄에 하나씩 입력하세요.');
    } else {
      if (!minimum().trim() || (hasMaximum() && !maximum().trim())) throw new Error('비교 값을 입력하세요.');
      validation = { type: type() as 'whole' | 'decimal', operator: operator(), minimum: Number(minimum()), allowBlank: allowBlank() };
      if (hasMaximum()) validation.maximum = Number(maximum());
    }
    await props.actions.write({ type: 'set_data_validation', ...target, validation });
    setNotice('규칙을 저장했습니다.');
  });

  return <>
    <button type="button" class={quietButtonClass} disabled={props.disabled} onClick={open}>데이터 유효성</button>
    <dialog ref={dialog} aria-labelledby="workbook-validation-title" onCancel={event => { if (busy()) event.preventDefault(); }}
      class="m-auto max-h-[85dvh] w-[min(32rem,calc(100vw-1.5rem))] overflow-auto rounded-lg border border-slate-200 bg-white p-4 shadow-xl backdrop:bg-slate-900/30 sm:p-6">
      <form class="grid gap-3" onSubmit={event => { event.preventDefault(); void write(false); }}>
        <h2 id="workbook-validation-title" class="text-lg font-semibold">데이터 유효성 규칙</h2>
        <fieldset class="grid gap-3" disabled={busy()}>
          <div class="grid gap-3 sm:grid-cols-2">
            <label class="grid gap-1 text-sm">워크시트
              <select class={field} value={sheet()} onChange={event => setSheet(event.currentTarget.value)}>
                <For each={sheets()}>{name => <option value={name}>{name}</option>}</For>
              </select>
            </label>
            <label class="grid gap-1 text-sm">범위
              <input autofocus required class={field} placeholder="A1:A5" value={range()} onInput={event => setRange(event.currentTarget.value)}/>
            </label>
          </div>
          <button type="button" class={buttonClass} onClick={() => void read()}>현재 규칙 불러오기</button>
          <label class="grid gap-1 text-sm">규칙 종류
            <select class={field} value={type()} onChange={event => {
              const value = event.currentTarget.value;
              if (value === 'list' || value === 'whole' || value === 'decimal') setType(value);
            }}>
              <option value="list">드롭다운 목록</option>
              <option value="whole">정수</option>
              <option value="decimal">숫자</option>
            </select>
          </label>
          <Show when={type() === 'list'} fallback={<>
            <label class="grid gap-1 text-sm">비교 조건
              <select class={field} value={operator()} onChange={event => setOperator(event.currentTarget.value)}>
                <For each={operators}>{([value, label]) => <option value={value}>{label}</option>}</For>
              </select>
            </label>
            <div class="grid gap-3 sm:grid-cols-2">
              <label class="grid gap-1 text-sm">{hasMaximum() ? '최솟값' : '비교 값'}
                <input type="number" step="any" class={field} value={minimum()} onInput={event => setMinimum(event.currentTarget.value)} />
              </label>
              <Show when={hasMaximum()}><label class="grid gap-1 text-sm">최댓값
                <input type="number" step="any" class={field} value={maximum()} onInput={event => setMaximum(event.currentTarget.value)} />
              </label></Show>
            </div>
          </>}>
            <label class="grid gap-1 text-sm">목록 값
              <textarea class={field} rows={3} placeholder="한 줄에 하나씩 입력" value={options()} onInput={event => setOptions(event.currentTarget.value)}/>
            </label>
          </Show>
          <label class="flex min-h-10 items-center gap-2 text-sm">
            <input type="checkbox" checked={allowBlank()} onChange={event => setAllowBlank(event.currentTarget.checked)} /> 빈 셀 허용
          </label>
        </fieldset>
        <Show when={error()}>{text => <p role="alert" class="text-sm text-red-700">{text()}</p>}</Show>
        <Show when={notice()}>{text => <p role="status" class="text-sm text-slate-700">{text()}</p>}</Show>
        <div class="flex flex-wrap justify-end gap-2">
          <button type="button" class={quietButtonClass} disabled={busy()} onClick={() => dialog.close()}>닫기</button>
          <button type="button" class={buttonClass} disabled={busy()} onClick={() => void write(true)}>규칙 삭제</button>
          <button type="submit" class={buttonClass} disabled={busy()}>{busy() ? '처리 중' : '규칙 저장'}</button>
        </div>
      </form>
    </dialog>
  </>;
}
