import { createSignal, For, Show } from 'solid-js';
import { buttonClass } from '../ui/editor-chrome';
import type { ObjectTextOperation, Paragraph, Snapshot } from './contracts';
import { utf8Length } from './validation';

export function DocumentSmartArtInsertToolbar(props: {
  target?: Paragraph;
  disabled: boolean;
  onApply: (operation: ObjectTextOperation) => boolean;
}) {
  const [error, setError] = createSignal('');
  const disabled = () => props.disabled || !props.target?.smartArtInsertable;
  return <Show when={props.target?.smartArtInsertable}><details class="min-w-0 shrink-0 border-b border-slate-200 bg-stone-50 px-3 text-xs sm:px-6">
    <summary class="min-h-11 cursor-pointer content-center focus-visible:outline-2 focus-visible:outline-teal-700">새 SmartArt 프로세스</summary>
    <form class="flex min-w-0 flex-wrap items-end gap-2 pb-2" onSubmit={event=>{
      event.preventDefault();
      const target = props.target;
      if (disabled() || !target) return;
      const field = event.currentTarget.elements.namedItem('processLabels') as HTMLTextAreaElement;
      const labels = field.value.trim().split(/\r?\n/).map(label=>label.trim().replace(/\s+/g, ' '));
      if (labels.length < 2 || labels.length > 12 || labels.some(label=>!label || utf8Length(label) > 48)) {
        setError('한 줄에 한 단계씩, 2~12단계를 입력하세요. 단계별로 UTF-8 48바이트까지 입력할 수 있습니다.');
        return;
      }
      const accepted = props.onApply({type:'insert_smartart', targetId:target.id, smartArtInsert:{labels}});
      setError(accepted ? '' : '다른 초안을 먼저 저장하거나 실행 취소하세요.');
      if (accepted) field.value = '';
    }}>
      <label class="flex min-w-0 flex-col gap-1">SmartArt 단계
        <textarea name="processLabels" rows="3" maxlength="588" required disabled={disabled()}
          class="min-h-11 max-w-full rounded border border-slate-300 px-2 py-1" aria-describedby="smartart-insert-help"/>
      </label>
      <button type="submit" class={buttonClass} disabled={disabled()}>SmartArt 삽입</button>
      <p id="smartart-insert-help" class="basis-full text-slate-600">한 줄에 한 단계씩 2~12단계를 입력하세요.</p>
      <Show when={error()}><p class="basis-full text-red-800" role="status">{error()}</p></Show>
    </form>
  </details></Show>;
}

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
      return label === undefined ? [] : [{ id:run.id, index, label, limit: run.object?.smartArt?.labelLimit ?? 256, key:`${run.id}/${index}` }];
    }) ?? []) : []) ?? [];
  const selected = () => edits().find(edit => edit.key === choice());
  return <Show when={edits().length}>
    <details class="min-w-0 shrink-0 border-b border-slate-200 bg-stone-50 px-3 text-xs sm:px-6">
      <summary class="min-h-11 cursor-pointer content-center focus-visible:outline-2 focus-visible:outline-teal-700">SmartArt 문구 편집</summary>
      <form class="flex min-w-0 flex-wrap items-end gap-2 pb-2" onSubmit={event=>{
        event.preventDefault();
        const target = selected();
        if (props.disabled || !target) return;
        const text = (event.currentTarget.elements.namedItem('label') as HTMLInputElement).value.trim().replace(/\s+/g, ' ');
        if (!text || utf8Length(text) > target.limit) {
          setError(`문구를 UTF-8 ${target.limit}바이트 이하로 입력하세요.`);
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
              <input name="label" maxLength={edit.limit} required disabled={props.disabled} value={edit.label}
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


export function DocumentSmartArtStructureToolbar(props: {
  snapshot?: Snapshot;
  disabled: boolean;
  onApply: (operation: ObjectTextOperation) => boolean;
}) {
  const [selectedID, select] = createSignal('');
  const [error, setError] = createSignal('');
  const [step, selectStep] = createSignal(1);
  const processes = () => props.snapshot?.blocks.flatMap(block => block.type==='paragraph'
    ? block.paragraph.runs.flatMap(run => {
      const process = run.object?.smartArt;
      const deleteEditable = run.object?.deleteEditable;
      return process&&(process.processEdit||deleteEditable)
        ? [{id:run.id, items:process.items, actions:process.processEdit, deleteEditable, moveUp:run.object?.moveSmartArtUp, moveDown:run.object?.moveSmartArtDown, frame:run.object?.smartArtFrame}] : [];
    }) : []) ?? [];
  const selected = () => processes().find(process=>process.id===selectedID());
  const submit = (action:'append'|'delete_last', label?:string) => {
    const target=selected(), expectedLast=target?.items.at(-1);
    if(props.disabled||!target||expectedLast===undefined) return;
    if(action==='append'&&(!target.actions?.append||!label||utf8Length(label)>48)) {
      setError('새 단계의 문구를 UTF-8 48바이트 이하로 입력하세요.');
      return;
    }
    if(action==='delete_last'&&!target.actions?.deleteLast) return;
    const accepted=props.onApply({type:'update_smartart_structure',targetId:target.id,smartArtStructure:{action,expectedLast,label}});
    setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
  };
  const moveStep = (delta: number) => {
    const target=selected(), index=step(), destination=index+delta;
    if(props.disabled||!target?.actions?.moveStep||index<1||index>target.items.length||destination<1||destination>target.items.length) return;
    const accepted=props.onApply({type:'update_smartart_structure',targetId:target.id,smartArtStructure:{
      action:'move_step',step:index,destination,expectedLast:target.items.at(-1)!,
      expectedStep:target.items[index-1]!,expectedDestination:target.items[destination-1]!,
    }});
    setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
  };
  const resizePlacement = (widthPoints:number) => {
    const target = selected(), width = Math.round(widthPoints * 12700);
    if (props.disabled || !target?.frame || !Number.isFinite(width) || width < 12700 || width > 18288000 ||
      width === target.frame.widthEmu) return;
    const accepted = props.onApply({type:'resize_smartart', targetId:target.id, smartArtWidthEmu:width});
    setError(accepted ? '' : '다른 초안을 먼저 저장하거나 실행 취소하세요.');
  };
  const movePlacement = (direction:'up'|'down') => {
    const target = selected();
    if (props.disabled || !target || !(direction==='up'?target.moveUp:target.moveDown)) return;
    const type = direction==='up'?'move_smartart_up':'move_smartart_down';
    const accepted = props.onApply({type, targetId:target.id});
    setError(accepted ? '' : '다른 초안을 먼저 저장하거나 실행 취소하세요.');
  };
  const deletePlacement = () => {
    const target = selected();
    if (props.disabled || !target?.deleteEditable) return;
    const accepted = props.onApply({type:'delete_smartart', targetId:target.id});
    setError(accepted ? '' : '다른 초안을 먼저 저장하거나 실행 취소하세요.');
  };
  return <Show when={processes().length}>
    <details class="min-w-0 shrink-0 border-b border-slate-200 bg-stone-50 px-3 text-xs sm:px-6">
      <summary class="min-h-11 cursor-pointer content-center focus-visible:outline-2 focus-visible:outline-teal-700">SmartArt 단계 편집</summary>
      <div class="flex min-w-0 flex-wrap items-end gap-2 pb-2">
        <label class="flex min-w-0 flex-col gap-1">SmartArt 프로세스
          <select aria-label="SmartArt 프로세스" class="editor-select min-h-11 max-w-56"
            value={selected()?.id??''} disabled={props.disabled} onChange={event=>{select(event.currentTarget.value);selectStep(1);setError('');}}>
            <option value="">프로세스 선택</option>
            <For each={processes()}>{(process,index)=><option value={process.id}>{index()+1}. {process.items[0]} · {process.items.length}단계</option>}</For>
          </select>
        </label>
        <Show when={selected()} keyed>{process=>
          <>
            <Show when={process.actions?.append}>
              <form class="flex min-w-0 flex-wrap items-end gap-2" onSubmit={event=>{
                event.preventDefault();
                const value=(event.currentTarget.elements.namedItem('newProcessStep') as HTMLInputElement).value.trim().replace(/\s+/g,' ');
                submit('append',value);
              }}>
                <label class="flex min-w-0 flex-col gap-1">새 SmartArt 단계
                  <input name="newProcessStep" maxlength="48" required disabled={props.disabled}
                    class="min-h-11 rounded border border-slate-300 px-2"/>
                </label>
                <button type="submit" class={buttonClass} disabled={props.disabled}>끝에 단계 추가</button>
              </form>
            </Show>
            <button type="button" class={buttonClass} disabled={props.disabled||!process.actions?.deleteLast}
              onClick={()=>submit('delete_last')}>마지막 단계 삭제</button>
            <Show when={process.actions?.moveStep}>
              <div class="flex min-w-0 flex-wrap items-end gap-2">
                <label class="flex min-w-0 flex-col gap-1">옮길 SmartArt 단계
                  <select aria-label="옮길 SmartArt 단계" class="editor-select min-h-11 max-w-56" disabled={props.disabled} value={step()}
                    onChange={event=>selectStep(Number(event.currentTarget.value))}>
                    <For each={process.items}>{(label,index)=><option value={index()+1}>{index()+1}. {label}</option>}</For>
                  </select>
                </label>
                <button type="button" class={buttonClass} disabled={props.disabled||step()<=1} onClick={()=>moveStep(-1)}>단계를 앞쪽으로 이동</button>
                <button type="button" class={buttonClass} disabled={props.disabled||step()>=process.items.length} onClick={()=>moveStep(1)}>단계를 뒤쪽으로 이동</button>
              </div>
            </Show>
            <Show when={process.moveUp || process.moveDown}>
              <button type="button" class={buttonClass} disabled={props.disabled||!process.moveUp} onClick={()=>movePlacement('up')}>SmartArt 위로 이동</button>
              <button type="button" class={buttonClass} disabled={props.disabled||!process.moveDown} onClick={()=>movePlacement('down')}>SmartArt 아래로 이동</button>
            </Show>
            <Show when={process.frame}>{frame=>
              <form class="flex min-w-0 flex-wrap items-end gap-2" onSubmit={event=>{
                event.preventDefault();
                const width = event.currentTarget.elements.namedItem('smartArtWidth') as HTMLInputElement;
                resizePlacement(width.valueAsNumber);
              }}>
                <label class="flex min-w-0 flex-col gap-1">SmartArt 너비 (pt)
                  <input name="smartArtWidth" type="number" min="1" max="1440" step="0.0001" required
                    value={Number((frame().widthEmu/12700).toFixed(4))} disabled={props.disabled}
                    class="min-h-11 w-24 rounded border border-slate-300 px-2"/>
                </label>
                <button type="submit" class={buttonClass} disabled={props.disabled}>SmartArt 크기 적용</button>
              </form>
            }</Show>
            <Show when={process.deleteEditable}>
              <button type="button" class={buttonClass} disabled={props.disabled} onClick={deletePlacement}>SmartArt 개체 삭제</button>
            </Show>
            <p class="text-slate-600">마지막 단계 {process.items.at(-1)}</p>
          </>
        }</Show>
        <Show when={error()}><p class="basis-full text-red-800" role="status">{error()}</p></Show>
      </div>
    </details>
  </Show>;
}
