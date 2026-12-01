import { createSignal, For, Index, onCleanup, onMount, Show } from 'solid-js';
import { render } from 'solid-js/web';
import { z } from 'zod';
import { connectWorkspaceBridge, publishEditorState } from '../ui/workspace-bridge';
import '../styles.css';

const snapshotSchema = z.object({
  id: z.string(),
  name: z.string(),
  revision: z.number().int().positive(),
  readOnly: z.boolean(),
  slides: z.array(z.object({ number: z.number().int().positive(), runs: z.array(z.string()) })),
});

type Snapshot = z.infer<typeof snapshotSchema>;
type TextEdit = { slide: number; run: number; expectedText: string; text: string };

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
  const [draft, setDraft] = createSignal<Record<string, TextEdit>>({});
  const [busy, setBusy] = createSignal(false);
  const [message, setMessage] = createSignal('');
  const [error, setError] = createSignal('');
  const dirty = () => Object.keys(draft()).length > 0;
  const state = () => ({ message: error() || message(), dirty: dirty(), busy: busy() });
  const publish = () => publishEditorState(state());
  const slideRuns = () => snapshot()?.slides.find(slide => slide.number === currentSlide())?.runs ?? [];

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
    const key = `${slide}:${run}`;
    setDraft(previous => {
      const next = { ...previous };
      if (text === expectedText) delete next[key];
      else next[key] = { slide, run, expectedText, text };
      return next;
    });
    setError('');
    setMessage(dirty() ? '저장할 텍스트 변경이 있습니다.' : '');
    publish();
  };

  const save = async () => {
    const base = snapshot();
    if (!base || base.readOnly || busy() || !dirty()) return;
    setBusy(true);
    setError('');
    publish();
    try {
      const next = await request('/api/pptx/operations', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ documentId: documentID, baseRevision: base.revision, operations: Object.values(draft()) }),
      });
      setSnapshot(next);
      setDraft({});
      setMessage('프레젠테이션을 저장했습니다.');
    } catch (problem) {
      setError(problem instanceof Error ? problem.message : '변경 사항을 저장할 수 없습니다.');
    } finally {
      setBusy(false);
      publish();
    }
  };

  const downloadURL = () => '/api/download?' + new URLSearchParams({
    document: documentID,
    session: documentID,
    revision: String(snapshot()?.revision ?? ''),
  });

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
          <button type="button" class={primary} disabled={!dirty() || busy() || snapshot()?.readOnly} onClick={() => void save()}>텍스트 저장</button>
          <Show when={snapshot() && !dirty() && !busy()}>
            <a class={button} href={downloadURL()} download="">PPTX 다운로드</a>
          </Show>
        </div>
      </header>
      <p role="status" class="text-sm text-slate-700">{busy() ? '프레젠테이션 처리 중…' : message()}</p>
      <Show when={error()}><p role="alert" class="rounded-md bg-red-50 p-3 text-sm text-red-900">{error()}</p></Show>
      <Show when={snapshot()}>{deck => (
        <div class="grid gap-4 sm:grid-cols-[10rem_minmax(0,1fr)]">
          <nav aria-label="슬라이드" class="flex flex-wrap content-start gap-2 sm:flex-col">
            <For each={deck().slides}>{slide => (
              <button type="button" class={button} aria-current={slide.number === currentSlide() ? 'true' : undefined} classList={{ 'ring-2 ring-teal-700': slide.number === currentSlide() }} onClick={() => setCurrentSlide(slide.number)}>슬라이드 {slide.number}</button>
            )}</For>
          </nav>
          <section aria-labelledby="slide-heading" class="min-w-0 rounded-lg border border-slate-200 bg-white p-4 sm:p-6">
            <h2 id="slide-heading" class="font-semibold">슬라이드 {currentSlide()} 텍스트</h2>
            <p class="mt-1 text-sm text-slate-600">{deck().readOnly ? '서명된 프레젠테이션입니다. 텍스트를 읽을 수 있습니다.' : '슬라이드 도형의 텍스트를 문서 순서대로 편집합니다.'}</p>
            <div class="mt-4 grid gap-3">
              <Index each={slideRuns()} fallback={<p class="text-sm text-slate-600">편집할 수 있는 텍스트가 없습니다.</p>}>{(text, index) => {
                const run = index + 1;
                return <label class="grid gap-1 text-sm text-slate-700">텍스트 {run}
                  <input class="min-w-0 rounded-md border border-slate-300 px-3 py-2 focus-visible:outline-2 focus-visible:outline-teal-700" readOnly={deck().readOnly} disabled={busy()} value={draft()[`${currentSlide()}:${run}`]?.text ?? text()} maxLength={16384} onInput={event => edit(currentSlide(), run, text(), event.currentTarget.value)}/>
                </label>;
              }}</Index>
            </div>
          </section>
        </div>
      )}</Show>
    </main>
  );
}

render(() => <PresentationEditor />, document.getElementById('root')!);
