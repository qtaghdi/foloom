import { createSignal, For, Index, onCleanup, onMount, Show } from 'solid-js';
import { render } from 'solid-js/web';
import { z } from 'zod';
import { downloadSavedDocument, startBrowserDownload } from '../transport/document-files';
import { connectWorkspaceBridge, publishEditorState } from '../ui/workspace-bridge';
import '../styles.css';

const geometrySchema = z.object({ x: z.number().int(), y: z.number().int(), cx: z.number().int().positive(), cy: z.number().int().positive() });
const objectSchema = z.object({ id: z.number().int().positive(), name: z.string(), kind: z.enum(['shape', 'picture']), geometry: geometrySchema, aspectLocked: z.boolean() });
const snapshotSchema = z.object({
  id: z.string(),
  name: z.string(),
  revision: z.number().int().positive(),
  readOnly: z.boolean(),
  slides: z.array(z.object({ number: z.number().int().positive(), runs: z.array(z.string()), objects: z.array(objectSchema) })),
});

type Snapshot = z.infer<typeof snapshotSchema>;
type Geometry = z.infer<typeof geometrySchema>;
type SlideObject = z.infer<typeof objectSchema>;
type TextEdit = { slide: number; run: number; expectedText: string; text: string };
type ObjectEdit = { slide: number; object: { id: number; expected: Geometry; geometry: Geometry } };
type OrderEdit = { order: number[] };
type StructureEdit = { structure: { append: true } | { delete: number } };
type Edit = TextEdit | ObjectEdit | OrderEdit;
const geometryFields = [
  { key: 'x', name: '가로 위치' },
  { key: 'y', name: '세로 위치' },
  { key: 'cx', name: '너비' },
  { key: 'cy', name: '높이' },
] as const;
const emuPerMM = 36_000;

const documentID = new URLSearchParams(window.location.search).get('document') ?? '';
const scope = new URLSearchParams({ document: documentID });
const button = 'editor-action rounded-md border border-slate-300 bg-white px-3 py-2 text-sm disabled:opacity-50 focus-visible:outline-2 focus-visible:outline-teal-700';
const primary = 'editor-action rounded-md bg-teal-800 px-3 py-2 text-sm text-white disabled:opacity-50 focus-visible:outline-2 focus-visible:outline-teal-700';

async function request(path: string, init?: RequestInit): Promise<Snapshot> {
  const response = await fetch(`${path}?${scope}`, init);
  const body: unknown = await response.json();
  if (!response.ok) {
    const error = z.object({ error: z.string() }).safeParse(body);
    throw new Error(error.success ? error.data.error : '프레젠테이션을 읽을 수 없습니다.');
  }
  const result = snapshotSchema.parse(body);
  if (result.id !== documentID) throw new Error('문서 ID가 일치하지 않습니다.');
  return result;
}

function PresentationEditor() {
  const [snapshot, setSnapshot] = createSignal<Snapshot>();
  const [currentSlide, setCurrentSlide] = createSignal(1);
  const [draft, setDraft] = createSignal<Record<string, Edit>>({});
  const [busy, setBusy] = createSignal(false);
  const [message, setMessage] = createSignal('');
  const [error, setError] = createSignal('');
  const dirty = () => Object.keys(draft()).length > 0;
  const state = () => ({ message: error() || message(), dirty: dirty(), busy: busy() });
  const publish = () => publishEditorState(state());
  const slide = () => snapshot()?.slides.find(item => item.number === currentSlide());
  const slideOrder = () => {
    const edit = draft().order;
    return edit && 'order' in edit ? edit.order : (snapshot()?.slides.map(item => item.number) ?? []);
  };
  const shownSlideNumber = () => slideOrder().indexOf(currentSlide()) + 1;
  const moveSlide = (offset: -1 | 1) => {
    const order = [...slideOrder()];
    const from = shownSlideNumber() - 1;
    const to = from + offset;
    if (from < 0 || to < 0 || to >= order.length) return;
    const [number] = order.splice(from, 1);
    order.splice(to, 0, number!);
    setDraft(previous => {
      const next = { ...previous };
      if (order.every((number, index) => number === index + 1)) delete next.order;
      else next.order = { order };
      return next;
    });
    setError('');
    setMessage(dirty() ? '저장할 변경이 있습니다.' : '');
    publish();
  };
  const textValue = (run: number, text: string) => {
    const change = draft()[`text:${currentSlide()}:${run}`];
    return change && 'text' in change ? change.text : text;
  };
  const geometryValue = (object: SlideObject) => {
    const change = draft()[`object:${currentSlide()}:${object.id}`];
    return change && 'object' in change ? change.object.geometry : object.geometry;
  };

  const refresh = async () => {
    if (busy()) return;
    if (dirty() && !window.confirm('편집 중인 입력을 버리고 현재 저장본을 읽을까요?')) return;
    setBusy(true);
    setError('');
    publish();
    try {
      const next = await request('/api/pptx');
      setSnapshot(next);
      setDraft({});
      if (!next.slides.some(slide => slide.number === currentSlide())) setCurrentSlide(1);
      setMessage('저장된 프레젠테이션을 불러왔습니다.');
    } catch (problem) {
      setError(problem instanceof Error ? problem.message : '프레젠테이션을 불러올 수 없습니다.');
    } finally {
      setBusy(false);
      publish();
    }
  };

  const edit = (slide: number, run: number, expectedText: string, text: string) => {
    const key = `text:${slide}:${run}`;
    setDraft(previous => {
      const next = { ...previous };
      if (text === expectedText) delete next[key];
      else next[key] = { slide, run, expectedText, text };
      return next;
    });
    setError('');
    setMessage(dirty() ? '저장할 변경이 있습니다.' : '');
    publish();
  };

  const editGeometry = (object: SlideObject, axis: keyof Geometry, input: HTMLInputElement, finish: boolean) => {
    const old = geometryValue(object);
    const value = Math.round(input.valueAsNumber * emuPerMM);
    const size = axis === 'cx' || axis === 'cy';
    if (!Number.isFinite(value) || value < (size ? 1 : -2147483648) || value > 2147483647) {
      if (!finish) return;
      input.value = String(old[axis] / emuPerMM);
      setError('개체 위치와 크기의 입력 범위를 확인하세요.');
      publish();
      return;
    }
    const key = `object:${currentSlide()}:${object.id}`;
    const geometry = { ...old, [axis]: value };
    setDraft(previous => {
      const next = { ...previous };
      if (geometryFields.every(field => geometry[field.key] === object.geometry[field.key])) delete next[key];
      else next[key] = { slide: currentSlide(), object: { id: object.id, expected: object.geometry, geometry } };
      return next;
    });
    setError('');
    setMessage(dirty() ? '저장할 변경이 있습니다.' : '');
    publish();
  };

  const commit = async (base: Snapshot, operations: (Edit | StructureEdit)[], position: number) => {
    setBusy(true);
    setError('');
    publish();
    try {
      const next = await request('/api/pptx/operations', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ documentId: documentID, baseRevision: base.revision, operations }),
      });
      setSnapshot(next);
      setCurrentSlide(position);
      setDraft({});
      setMessage('프레젠테이션을 저장했습니다.');
    } catch (problem) {
      setError(problem instanceof Error ? problem.message : '변경 사항을 저장할 수 없습니다.');
    } finally {
      setBusy(false);
      publish();
    }
  };

  const save = async () => {
    const base = snapshot();
    if (!base || base.readOnly || busy() || !dirty()) return;
    await commit(base, Object.values(draft()), shownSlideNumber() || 1);
  };

  const changeStructure = async (action: 'append' | 'delete') => {
    const base = snapshot();
    if (!base || base.readOnly || busy() || dirty()) return;
    const count = base.slides.length;
    if (action === 'append') await commit(base, [{ structure: { append: true } }], count + 1);
    else if (count > 1 && window.confirm(`슬라이드 ${currentSlide()} 삭제를 저장할까요?`)) {
      await commit(base, [{ structure: { delete: currentSlide() } }], Math.min(currentSlide(), count - 1));
    }
  };

  const download = async () => {
    const saved = snapshot();
    if (!saved || dirty() || busy()) return;
    setBusy(true);
    setError('');
    publish();
    try {
      startBrowserDownload(await downloadSavedDocument(saved, 'pptx'));
      setMessage('브라우저에 다운로드를 요청했습니다.');
    } catch (problem) {
      setError(problem instanceof Error ? problem.message : '다운로드를 준비할 수 없습니다.');
    } finally {
      setBusy(false);
      publish();
    }
  };

  onMount(() => {
    const disconnect = connectWorkspaceBridge(state, save);
    const onUnload = (event: BeforeUnloadEvent) => {
      if (dirty() || busy()) { event.preventDefault(); event.returnValue = ''; }
    };
    window.addEventListener('beforeunload', onUnload);
    onCleanup(() => { disconnect(); window.removeEventListener('beforeunload', onUnload); });
    if (documentID) void refresh();
    else setError('작업 공간에서 프레젠테이션을 선택해 주세요.');
  });

  return (
    <main class="mx-auto flex max-w-6xl flex-col gap-4 p-4 sm:p-6">
      <header class="flex flex-wrap items-center justify-between gap-3 border-b border-slate-200 pb-4">
        <h1 class="max-w-full overflow-hidden text-lg font-semibold break-words">{snapshot()?.name ?? '프레젠테이션'}</h1>
        <div class="flex flex-wrap gap-2">
          <button type="button" class={button} disabled={busy() || !documentID} onClick={() => void refresh()}>다시 읽기</button>
          <button type="button" class={primary} disabled={!dirty() || busy() || snapshot()?.readOnly} onClick={() => void save()}>변경 저장</button>
          <button type="button" class={button} disabled={!snapshot() || dirty() || busy()} onClick={() => void download()}>PPTX 다운로드</button>
        </div>
      </header>
      <p role="status" class="text-sm text-slate-700">{busy() ? '프레젠테이션 처리 중…' : message()}</p>
      <Show when={error()}><p role="alert" class="rounded-md bg-red-50 p-3 text-sm text-red-900">{error()}</p></Show>
      <Show when={snapshot()}>{deck => (
        <div class="grid gap-4 sm:grid-cols-[10rem_minmax(0,1fr)]">
          <nav aria-label="슬라이드" class="flex flex-wrap content-start gap-2 sm:flex-col">
            <Show when={!deck().readOnly}>
              <button type="button" class={button} disabled={busy() || dirty() || !slideOrder().length} onClick={() => void changeStructure('append')}>슬라이드 추가</button>
            </Show>
            <For each={slideOrder()}>{(number, index) => (
              <button type="button" class={button} aria-current={number === currentSlide() ? 'true' : undefined} classList={{ 'ring-2 ring-teal-700': number === currentSlide() }} onClick={() => setCurrentSlide(number)}>슬라이드 {index() + 1}</button>
            )}</For>
          </nav>
          <section aria-labelledby="slide-heading" class="min-w-0 rounded-lg border border-slate-200 bg-white p-4 sm:p-6">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <h2 id="slide-heading" class="font-semibold">슬라이드 {shownSlideNumber() || 1} 텍스트</h2>
              <Show when={slideOrder().length > 1 && !deck().readOnly}>
                <div class="flex flex-wrap gap-2">
                  <button type="button" class={button} disabled={busy() || shownSlideNumber() <= 1} onClick={() => moveSlide(-1)}>앞으로 이동</button>
                  <button type="button" class={button} disabled={busy() || shownSlideNumber() >= slideOrder().length} onClick={() => moveSlide(1)}>뒤로 이동</button>
                  <button type="button" class={button} disabled={busy() || dirty()} onClick={() => void changeStructure('delete')}>슬라이드 삭제</button>
                </div>
              </Show>
            </div>
            <p class="mt-1 text-sm text-slate-600">{deck().readOnly ? '서명된 프레젠테이션입니다. 텍스트를 읽을 수 있습니다.' : '슬라이드 도형의 텍스트를 문서 순서대로 편집합니다.'}</p>
            <div class="mt-4 grid gap-3">
              <Index each={slide()?.runs ?? []} fallback={<p class="text-sm text-slate-600">편집할 수 있는 텍스트가 없습니다.</p>}>{(text, index) => {
                const run = index + 1;
                return <label class="grid gap-1 text-sm text-slate-700">텍스트 {run}
                  <input class="min-w-0 rounded-md border border-slate-300 px-3 py-2 focus-visible:outline-2 focus-visible:outline-teal-700" readOnly={deck().readOnly} disabled={busy()} value={textValue(run, text())} maxLength={16384} onInput={event => edit(currentSlide(), run, text(), event.currentTarget.value)}/>
                </label>;
              }}</Index>
            </div>
            <Show when={(slide()?.objects.length ?? 0) > 0}>
              <h3 class="mt-6 border-t border-slate-200 pt-4 font-semibold">개체 위치와 크기</h3>
              <For each={slide()?.objects}>{object => (
                <fieldset class="mt-3 rounded-md border border-slate-200 p-3" disabled={busy() || deck().readOnly}>
                  <legend class="max-w-full px-1 text-sm font-medium break-words">{object.name || `${object.kind === 'picture' ? '그림' : '도형'} ${object.id}`}</legend>
                  <div class="grid grid-cols-2 gap-3">
                    <For each={geometryFields}>{field => (
                      <label class="grid gap-1 text-sm text-slate-700">{field.name} (mm)
                        <input type="number" step="any" class="min-w-0 rounded-md border border-slate-300 px-2 py-2 focus-visible:outline-2 focus-visible:outline-teal-700 disabled:bg-slate-100"
                          disabled={object.aspectLocked && (field.key === 'cx' || field.key === 'cy')}
                          value={geometryValue(object)[field.key] / emuPerMM}
                          onInput={event => editGeometry(object, field.key, event.currentTarget, false)}
                          onChange={event => editGeometry(object, field.key, event.currentTarget, true)}/>
                      </label>
                    )}</For>
                  </div>
                  <Show when={object.aspectLocked}><p class="mt-2 text-xs text-slate-600">이 개체는 크기 비율이 잠겨 있습니다.</p></Show>
                </fieldset>
              )}</For>
            </Show>
          </section>
        </div>
      )}</Show>
    </main>
  );
}

render(() => <PresentationEditor />, document.getElementById('root')!);
