import { createMemo, createSignal, For, Show } from 'solid-js';
import { buttonClass } from '../ui/editor-chrome';
import type { EmbeddedPackageOperation, Snapshot } from './contracts';

export function DocumentEmbeddedToolbar(props: {
  snapshot?: Snapshot;
  disabled: boolean;
  pending: boolean;
  onApply: (operation: EmbeddedPackageOperation) => boolean;
}) {
  const options = createMemo(() => props.snapshot?.blocks.flatMap(block => block.type === 'paragraph'
    ? block.paragraph.runs.filter(run => run.object?.embedded?.replaceable) : []) ?? []);
  const [selected, setSelected] = createSignal('');
  const [status, setStatus] = createSignal('');
  const [error, setError] = createSignal('');
  const [reading, setReading] = createSignal(false);
  const target = () => options().find(run => run.id === selected()) ?? options()[0];
  const disabled = () => props.disabled || props.pending || reading();
  let picker!: HTMLInputElement;
  const prepare = async (file: File, targetId: string, extension: string) => {
    setError('');
    setStatus('');
    if (!file.name.toLowerCase().endsWith('.' + extension) || !file.size || file.size > 512 * 1024) {
      setError(`512 KiB 이하의 ${extension.toUpperCase()} 파일을 선택하세요.`);
      return;
    }
    setReading(true);
    try {
      const bytes = new Uint8Array(await file.arrayBuffer());
      let binary = '';
      for (let start = 0; start < bytes.length; start += 8192) {
        binary += String.fromCharCode(...bytes.subarray(start, start + 8192));
      }
      if (target()?.id !== targetId || !props.onApply({ type: 'update_embedded_package', targetId, embeddedBase64: btoa(binary) })) {
        setError('대상이 변경됐거나 다른 초안이 열려 있습니다. 이 문서를 새로 읽고 다시 선택하세요.');
        return;
      }
      setStatus('개체 사본을 준비했습니다. 문서를 저장하면 교체됩니다.');
    } catch {
      setError('파일을 읽을 수 없습니다.');
    } finally {
      setReading(false);
    }
  };
  return <Show when={options().length}>
    <details class="min-w-0 shrink-0 border-b border-slate-200 bg-stone-50 px-3 text-xs sm:px-6">
      <summary class="min-h-11 cursor-pointer content-center focus-visible:outline-2 focus-visible:outline-teal-700">내장 문서</summary>
      <div class="flex min-w-0 flex-wrap items-center gap-2 pb-2">
        <label class="grid min-w-0 gap-1">교체할 내장 문서
          <select class="editor-select min-h-11 max-w-52" value={target()?.id ?? ''} disabled={disabled()}
            onChange={event => { setSelected(event.currentTarget.value); setStatus(''); setError(''); }}>
            <For each={options()}>{(run, index) => <option value={run.id}>{(index() + 1) + '. ' + run.object!.embedded!.name}</option>}</For>
          </select>
        </label>
        <button type="button" class={buttonClass} disabled={disabled() || !target()} onClick={() => picker.click()}>교체할 파일 선택</button>
        <input ref={picker} type="file" class="hidden" accept={'.' + (target()?.object?.embedded?.format ?? '')}
          onChange={event => {
            const file = event.currentTarget.files?.[0];
            const item = target();
            event.currentTarget.value = '';
            const format = item?.object?.embedded?.format;
            if (file && item && format && !disabled()) void prepare(file, item.id, format);
          }}/>
        <Show when={props.pending && status()}><p role="status" class="basis-full">{status()}</p></Show>
        <Show when={error()}><p role="alert" class="basis-full text-red-700">{error()}</p></Show>
      </div>
    </details>
  </Show>;
}
