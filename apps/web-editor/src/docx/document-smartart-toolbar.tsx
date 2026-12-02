import { createSignal, For, Show } from 'solid-js';
import { buttonClass } from '../ui/editor-chrome';
import type { ObjectTextOperation, Snapshot } from './contracts';
import { utf8Length } from './validation';

export function DocumentSmartArtToolbar(props: {
  snapshot?: Snapshot;
  disabled: boolean;
  onApply: (operation: ObjectTextOperation) => boolean;
}) {
  const [choice, setChoice] = createSignal('');
  const [error, setError] = createSignal('');
  const edits = () => props.snapshot?.blocks.flatMap(block => block.type === 'paragraph' ? block.paragraph.runs.flatMap(run =>
    run.object?.smartArt?.editableItems?.flatMap(index => {
      const label = run.object?.smartArt?.items[index - 1];
      return label === undefined ? [] : [{ id:run.id, index, label, key:`${run.id}/${index}` }];
    }) ?? []) : []) ?? [];
  const selected = () => edits().find(edit => edit.key === choice());
  return <Show when={edits().length}>
    <details class="min-w-0 shrink-0 border-b border-slate-200 bg-stone-50 px-3 text-xs sm:px-6">
      <summary class="min-h-11 cursor-pointer content-center focus-visible:outline-2 focus-visible:outline-teal-700">SmartArt 문구 편집</summary>
      <form class="flex min-w-0 flex-wrap items-end gap-2 pb-2" onSubmit={event=>{
        event.preventDefault();
        const target = selected();
        if (props.disabled || !target) return;
        const text = (event.currentTarget.elements.namedItem('label') as HTMLInputElement).value.trim().replace(/s+/g, ' ');
        if (!text || utf8Length(text) > 256) {
          setError('문구를 UTF-8 256바이트 이하로 입력하세요.');
          return;
        }
        if (text === target.label) return;
        const saved = props.onApply({type:'update_smartart_text',targetId:target.id,smartArtItem:target.index,expectedText:target.label,text});
        setError(saved ? '' : '다른 초안을 먼저 저장하거나 실행 취소하세요.');
      }}>
        <label class="flex min-w-0 flex-col gap-1">SmartArt 항목
          <select aria-label="SmartArt 항목" class="editor-select min-h-11 max-w-56" value={selected()?.key ?? ''}
            disabled={props.disabled} onChange={event=>{setChoice(event.currentTarget.value);setError('');}}>
            <option value="">편집할 항목 선택</option>
            <For each={edits()}>{(edit,index)=><option value={edit.key}>{index()+1}. {edit.label.slice(0,60)}</option>}</For>
          </select>
        </label>
        <Show when={selected()} keyed>{edit=>
          <>
            <label class="flex min-w-0 flex-col gap-1">새 SmartArt 문구
              <input name="label" maxlength="256" required disabled={props.disabled} value={edit.label}
                class="min-h-11 rounded border border-slate-300 px-2"/>
            </label>
            <button type="submit" class={buttonClass} disabled={props.disabled}>SmartArt 문구 적용</button>
          </>
        }</Show>
        <Show when={error()}><p class="basis-full text-red-800" role="status">{error()}</p></Show>
      </form>
    </details>
  </Show>;
}
