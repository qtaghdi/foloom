import { createSignal, For, Show } from 'solid-js';
import { buttonClass } from '../ui/editor-chrome';
import type { RepeatSectionOperation, Snapshot } from './contracts';
import { utf8Length } from './validation';

export function DocumentRepeatToolbar(props: {
  snapshot?: Snapshot;
  disabled: boolean;
  onApply: (operation: RepeatSectionOperation) => boolean;
}) {
  const [sectionId, setSectionId] = createSignal('');
  const [itemIndex, setItemIndex] = createSignal(0);
  const [error, setError] = createSignal('');
  const sections = () => props.snapshot?.blocks.flatMap(block => block.type === 'paragraph'
    ? block.paragraph.runs.filter(run => run.object?.repeatSection)
    : []) ?? [];
  const selected = () => sections().find(run => run.id === sectionId());
  const submit = (action: RepeatSectionOperation['repeatSection']['action'], text = '') => {
    const run = selected(), index = itemIndex(), repeat = run?.object?.repeatSection;
    const expectedText = repeat?.items[index - 1];
    if (props.disabled || !run || !repeat?.editable || expectedText === undefined) return;
    if (action === 'update_text' && (text === expectedText || utf8Length(text) > 1024)) {
      setError(text === expectedText ? '' : '텍스트를 UTF-8 1024바이트 이하로 줄이세요.');
      return;
    }
    const accepted = props.onApply({type:'edit_repeat_section', targetId:run.id, expectedText, text, repeatSection:{action,index}});
    setError(accepted ? '' : '다른 초안을 먼저 저장하거나 실행 취소하세요.');
  };
  return <Show when={sections().length}>
    <details class="min-w-0 shrink-0 border-b border-slate-200 bg-stone-50 px-3 text-xs sm:px-6">
      <summary class="min-h-11 cursor-pointer content-center focus-visible:outline-2 focus-visible:outline-teal-700">반복 구역 편집</summary>
      <div class="flex min-w-0 flex-wrap items-end gap-2 pb-2">
        <label class="flex min-w-0 flex-col gap-1">반복 구역
          <select aria-label="반복 구역" class="editor-select min-h-11 max-w-56" value={selected()?.id ?? ''} disabled={props.disabled}
            onChange={e => {setSectionId(e.currentTarget.value);setItemIndex(0);setError('');}}>
            <option value="">반복 구역 선택</option>
            <For each={sections()}>{(run,index)=>
              <option value={run.id}>{index()+1}. {run.object?.label || '반복 구역'}</option>
            }</For>
          </select>
        </label>
        <Show when={selected()} keyed>{run => {
          const repeat = run.object!.repeatSection!;
          return <Show when={repeat.editable} fallback={<p class="text-slate-600">이 반복 구역은 읽기 전용입니다.</p>}>
            <label class="flex min-w-0 flex-col gap-1">반복 항목
              <select aria-label="반복 항목" class="editor-select min-h-11 max-w-56" value={itemIndex()} disabled={props.disabled}
                onChange={e => {setItemIndex(Number(e.currentTarget.value));setError('');}}>
                <option value="0">항목 선택</option>
                <For each={repeat.items}>{(text,index)=>
                  <option value={index()+1}>{index()+1}. {text.slice(0,60) || '빈 항목'}</option>
                }</For>
              </select>
            </label>
            <Show when={itemIndex() > 0}>
              <form class="flex min-w-0 flex-wrap items-end gap-2" onSubmit={e => {
                e.preventDefault();
                submit('update_text', (e.currentTarget.elements.namedItem('repeatText') as HTMLInputElement).value);
              }}>
                <label class="flex min-w-0 flex-col gap-1">반복 항목 텍스트
                  <input type="text" name="repeatText" value={repeat.items[itemIndex()-1] ?? ''} maxlength="1024"
                    disabled={props.disabled} class="min-h-11 rounded border border-slate-300 px-2"/>
                </label>
                <button type="submit" class={buttonClass} disabled={props.disabled}>항목 내용 적용</button>
              </form>
              <Show when={repeat.structuralEditable} fallback={<p class="text-slate-600">이 반복 구역은 항목의 추가·삭제가 잠겨 있습니다.</p>}>
                <button type="button" class={buttonClass} disabled={props.disabled || repeat.items.length >= 32}
                  onClick={() => submit('duplicate')}>항목 복제</button>
                <button type="button" class={buttonClass} disabled={props.disabled || repeat.items.length <= 1}
                  onClick={() => submit('delete')}>항목 삭제</button>
              </Show>
            </Show>
          </Show>;
        }}</Show>
        <Show when={error()}><p class="basis-full text-red-800" role="status">{error()}</p></Show>
      </div>
    </details>
  </Show>;
}
