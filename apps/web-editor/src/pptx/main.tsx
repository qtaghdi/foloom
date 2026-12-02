import { createSignal, For, Index, onCleanup, onMount, Show } from 'solid-js';
import { render } from 'solid-js/web';
import { z } from 'zod';
import { downloadSavedDocument, startBrowserDownload } from '../transport/document-files';
import { connectWorkspaceBridge, publishEditorState } from '../ui/workspace-bridge';
import { OfficePrint } from '../ui/office-print';
import { EditorHeader, buttonClass as button, primaryButtonClass as primary } from '../ui/editor-chrome';
import { initializeI18n, locale, source, t } from '../i18n';
import { AddSlideObject, EditSlideObject, type AuthoringAction } from './object-authoring';
import { PlacementBoard, emuPerMM, maxCoordinate, minCoordinate } from './placement-board';
import { SlidePreview } from './slide-preview';
import { PresentationMode } from './presentation-mode';
import { objectSchema, type Geometry, type SlideObject } from './placement-types';
import '../styles.css';
import './presentation-desk.css';

const rgb = z.string().regex(/^#[0-9A-F]{6}$/);
const literalTitleFamily = z.string().refine(value =>
  [...value].length <= 64 && value.trim() === value && /^[\p{L}\p{Nd} -]+$/u.test(value));
const masterTextValue = z.string().refine(value => [...value].length <= 256 &&
  ![...value].some(ch => ch !== '\t' && (ch.charCodeAt(0) < 32 || ch.charCodeAt(0) === 0xFFFE || ch.charCodeAt(0) === 0xFFFF)));
const titleFamily = z.union([literalTitleFamily, z.enum(['+mj-lt', '+mn-lt'])]);
const themeSlot = z.enum(['accent1', 'accent2', 'accent3', 'accent4', 'accent5', 'accent6']);
const snapshotSchema = z.object({
  id: z.string(),
  name: z.string(),
  revision: z.number().int().positive(),
  readOnly: z.boolean(),
  canUndo: z.boolean().default(false),
  canRedo: z.boolean().default(false),
  layouts: z.array(z.object({ id: z.number().int().positive(), name: z.string().optional(),
    type: z.string().optional(), master: z.number().int().positive() })).max(128).default([]),
  masterBackgrounds: z.array(z.object({ master: z.number().int().positive(), color: rgb })).max(24).default([]),
  masterTitleFonts: z.array(z.object({ master: z.number().int().positive(), family: titleFamily })).max(24).default([]),
  masterTexts: z.array(z.object({ master: z.number().int().positive(), id: z.number().int().positive(),
    name: z.string().optional(), text: masterTextValue })).max(576).default([]),
  themeAccents: z.array(z.object({ theme: z.number().int().positive(), slot: themeSlot, color: rgb })).max(144).default([]),
  slideSize: z.object({ widthEmu: z.number().int().positive(), heightEmu: z.number().int().positive() }).optional(),
  slides: z.array(z.object({ number: z.number().int().positive(), runs: z.array(z.string()), objects: z.array(objectSchema), groupedObjects: z.array(objectSchema).optional(),
    notes: z.object({ runs: z.array(z.string()), editable: z.boolean() }).optional(),
    background: rgb.optional(),
    layout: z.number().int().positive().optional(), canChangeLayout: z.boolean().optional(), compatibleLayouts: z.array(z.number().int().positive()).max(127).default([]) })),
});

type Snapshot = z.infer<typeof snapshotSchema>;
type TextEdit = { slide: number; run: number; expectedText: string; text: string };
type ObjectEdit = { slide: number; object: { id: number; expected: Geometry; geometry: Geometry } };
type OrderEdit = { order: number[] };
type StructureEdit = { structure: { append: true; layout?: number } | { delete: number } |
  { changeLayout: { slide: number; expected: number; layout: number } } |
  { masterBackground: { master: number; expected: string; color: string } } |
  { masterTitleFont: { master: number; expected: string; family: string } } |
  { masterText: { master: number; id: number; expectedText: string; text: string } } |
  { themeAccent: { theme: number; slot: z.infer<typeof themeSlot>; expected: string; color: string } } };
type AuthoringEdit = { slide: number; authoring: AuthoringAction };
type NoteEdit = { slide: number; note: Omit<TextEdit, 'slide'> };
type Edit = TextEdit | ObjectEdit | OrderEdit | NoteEdit;
type HistoryDirection = 'undo' | 'redo';
type Commit = { operations: (Edit | StructureEdit | AuthoringEdit)[] } | { direction: HistoryDirection };
const groupText = {
  'ko': { name: '그룹', hint: '그룹은 위치만 변경할 수 있습니다.' },
  'en': { name: 'Group', hint: 'You can move this group as a whole.' },
  'ja': { name: 'グループ', hint: 'このグループは全体の位置を変更できます。' },
  'zh-CN': { name: '组合', hint: '可整体移动此组合。' },
};
const geometryFields = [
  { key: 'x', label: 'slideObjectX' },
  { key: 'y', label: 'slideObjectY' },
  { key: 'cx', label: 'slideObjectWidth' },
  { key: 'cy', label: 'slideObjectHeight' },
] as const;

const documentID = new URLSearchParams(window.location.search).get('document') ?? '';
const scope = new URLSearchParams({ document: documentID });
const pictureURL = (revision: number, slide: number, id: number) =>
  `/api/pptx/picture?${new URLSearchParams({ document: documentID, revision: String(revision), slide: String(slide), object: String(id) })}`;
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
  const [selectedObject, setSelectedObject] = createSignal<number>();
  const [busy, setBusy] = createSignal(false);
  const [selectedLayout, setSelectedLayout] = createSignal<number>();
  const [presenting, setPresenting] = createSignal(false);
  const [message, setMessage] = createSignal('');
  const [error, setError] = createSignal('');
  const dirty = () => Object.keys(draft()).length > 0;
  const state = () => ({ message: error() || message(), dirty: dirty(), busy: busy() });
  const publish = () => publishEditorState(state());
  const objectLabel = (object: SlideObject) => object.name || `${object.kind === 'group' ? groupText[locale()].name : object.kind === 'picture' ? '그림' : '도형'} ${object.id}`;
  const slide = () => snapshot()?.slides.find(item => item.number === currentSlide());
  const [themeAccentKey, setThemeAccentKey] = createSignal('');
  const accentKey = (accent: Snapshot['themeAccents'][number]) => `${accent.theme}:${accent.slot}`;
  const selectedAccent = () => {
    const accents = snapshot()?.themeAccents ?? [];
    return accents.find(accent => accentKey(accent) === themeAccentKey()) ?? accents[0];
  };
  const selectedAccentKey = () => {
    const accent = selectedAccent();
    return accent ? accentKey(accent) : '';
  };
  const navigateSlide = (number: number) => {
    if (number === currentSlide()) return;
    setSelectedObject(undefined);
    setCurrentSlide(number);
  };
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
    setMessage(dirty() ? source('presentationChangesPending') : '');
    publish();
  };
  const textValue = (run: number, text: string) => {
    const change = draft()[`text:${currentSlide()}:${run}`];
    return change && 'text' in change ? change.text : text;
  };
  const noteValue = (run: number, text: string) => {
    const change = draft()[`note:${currentSlide()}:${run}`];
    return change && 'note' in change ? change.note.text : text;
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
      if (!next.slides.some(slide => slide.number === currentSlide())) navigateSlide(1);
      setSelectedObject(undefined);
      setMessage(source('presentationLoaded'));
    } catch (problem) {
      setError(problem instanceof Error ? problem.message : '프레젠테이션을 불러올 수 없습니다.');
    } finally {
      setBusy(false);
      publish();
    }
  };

  const edit = (slide: number, run: number, expectedText: string, text: string, notes = false) => {
    const key = `${notes ? 'note' : 'text'}:${slide}:${run}`;
    setDraft(previous => {
      const next = { ...previous };
      if (text === expectedText) delete next[key];
      else next[key] = notes ? { slide, note: { run, expectedText, text } } : { slide, run, expectedText, text };
      return next;
    });
    setError('');
    setMessage(dirty() ? source('presentationChangesPending') : '');
    publish();
  };

  const stageGeometry = (object: SlideObject, geometry: Geometry) => {
    if (busy() || snapshot()?.readOnly) return;
    const key = `object:${currentSlide()}:${object.id}`;
    setDraft(previous => {
      const next = { ...previous };
      if (geometryFields.every(field => geometry[field.key] === object.geometry[field.key])) delete next[key];
      else next[key] = { slide: currentSlide(), object: { id: object.id, expected: object.geometry, geometry } };
      return next;
    });
    setError('');
    setMessage(dirty() ? source('presentationChangesPending') : '');
    publish();
  };

  const editGeometry = (object: SlideObject, axis: keyof Geometry, input: HTMLInputElement, finish: boolean) => {
    const old = geometryValue(object);
    const value = Math.round(input.valueAsNumber * emuPerMM);
    const size = axis === 'cx' || axis === 'cy';
    if (size && object.moveOnly) return;
    if (!Number.isFinite(value) || value < (size ? 1 : minCoordinate) || value > maxCoordinate) {
      if (!finish) return;
      input.value = String(old[axis] / emuPerMM);
      setError('개체 위치와 크기의 입력 범위를 확인하세요.');
      publish();
      return;
    }
    stageGeometry(object, { ...old, [axis]: value });
  };

  const commit = async (base: Snapshot, change: Commit, position: number) => {
    const history = 'direction' in change;
    setBusy(true);
    setError('');
    publish();
    try {
      const next = await request(history ? '/api/pptx/history' : '/api/pptx/operations', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ documentId: documentID, baseRevision: base.revision, ...change }),
      });
      setSnapshot(next);
      navigateSlide(Math.max(1, Math.min(position, next.slides.length)));
      if (history || change.operations.some(operation => 'structure' in operation)) setSelectedObject(undefined);
      if (!history) {
        const action = change.operations[0];
        if (action && 'authoring' in action) {
          if ('add' in action.authoring) setSelectedObject(next.slides[position - 1]?.objects.at(-1)?.id);
          else if ('delete' in action.authoring) setSelectedObject(undefined);
        }
      }
      setDraft({});
      setMessage(source(history ? change.direction === 'undo' ? 'presentationUndoSaved' : 'presentationRedoSaved' : 'presentationSaved'));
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
    await commit(base, { operations: Object.values(draft()) }, shownSlideNumber() || 1);
  };

  const restoreHistory = async (direction: HistoryDirection) => {
    const base = snapshot();
    const available = direction === 'undo' ? base?.canUndo : base?.canRedo;
    if (!base || base.readOnly || busy() || dirty() || !available) return;
    await commit(base, { direction }, currentSlide());
  };

  const changeStructure = async (action: 'append' | 'delete') => {
    const base = snapshot();
    if (!base || base.readOnly || busy() || dirty()) return;
    const count = base.slides.length;
    if (action === 'append') {
      const layout = base.layouts.find(item => item.id === selectedLayout())?.id;
      await commit(base, { operations: [{ structure: { append: true, layout } }] }, count + 1);
    }
    else if (count > 1 && window.confirm(`슬라이드 ${currentSlide()} 삭제를 저장할까요?`)) {
      await commit(base, { operations: [{ structure: { delete: currentSlide() } }] }, Math.min(currentSlide(), count - 1));
    }
  };

  const changeCurrentLayout = async (layout: number) => {
    const base = snapshot(), selected = slide();
    if (!base || !selected?.canChangeLayout || !selected.layout || !Number.isInteger(layout) ||
      !selected.compatibleLayouts.includes(layout) || base.readOnly || busy() || dirty()) return;
    await commit(base, { operations: [{ structure: {
      changeLayout: { slide: selected.number, expected: selected.layout, layout },
    } }] }, selected.number);
  };

  const changeMasterBackground = async (master: number, color: string) => {
    const base = snapshot();
    const background = base?.masterBackgrounds.find(item => item.master === master);
    if (!base || !background || base.readOnly || busy() || dirty() || !rgb.safeParse(color).success || background.color === color) return;
    await commit(base, { operations: [{ structure: {
      masterBackground: { master, expected: background.color, color },
    } }] }, currentSlide());
  };

  const changeMasterTitleFont = async (master: number, family: string) => {
    const base = snapshot();
    const title = base?.masterTitleFonts.find(item => item.master === master);
    if (!base || !title || base.readOnly || busy() || dirty() || title.family === family) return;
    if (!literalTitleFamily.safeParse(family).success) {
      setError(t('slideMasterTitleFontInvalid'));
      return;
    }
    await commit(base, { operations: [{ structure: {
      masterTitleFont: { master, expected: title.family, family },
    } }] }, currentSlide());
  };

  const changeMasterText = async (master: number, id: number, text: string) => {
    const base = snapshot();
    const entry = base?.masterTexts.find(item => item.master === master && item.id === id);
    if (!base || !entry || base.readOnly || busy() || dirty() || entry.text === text) return;
    if (!masterTextValue.safeParse(text).success) {
      setError(t('slideMasterTextInvalid'));
      return;
    }
    await commit(base, { operations: [{ structure: {
      masterText: { master, id, expectedText: entry.text, text },
    } }] }, currentSlide());
  };

  const changeThemeAccent = async (color: string) => {
    const base = snapshot(), accent = selectedAccent();
    if (!base || !accent || base.readOnly || busy() || dirty() || !rgb.safeParse(color).success || accent.color === color) return;
    await commit(base, { operations: [{ structure: {
      themeAccent: { theme: accent.theme, slot: accent.slot, expected: accent.color, color },
    } }] }, currentSlide());
  };

  const authorObject = async (authoring: AuthoringAction) => {
    const base = snapshot();
    if (!base || base.readOnly || busy() || dirty()) return;
    await commit(base, { operations: [{ slide: currentSlide(), authoring }] }, currentSlide());
  };

  const defaultObjectPosition = (size: { widthEmu: number; heightEmu: number }): Geometry => {
    const offset = (slide()?.objects.length ?? 0) % 6;
    return {
      x: Math.floor(size.widthEmu * (20 + offset * 2) / 100),
      y: Math.floor(size.heightEmu * (30 + offset * 3) / 100),
      cx: Math.max(1, Math.floor(size.widthEmu * 0.44)),
      cy: Math.max(1, Math.floor(size.heightEmu * 0.19)),
    };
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
    const disconnectI18n = initializeI18n();
    const disconnect = connectWorkspaceBridge(state, save);
    const onUnload = (event: BeforeUnloadEvent) => {
      if (dirty() || busy()) { event.preventDefault(); event.returnValue = ''; }
    };
    window.addEventListener('beforeunload', onUnload);
    onCleanup(() => { disconnect(); disconnectI18n(); window.removeEventListener('beforeunload', onUnload); });
    if (documentID) void refresh();
    else setError('작업 공간에서 프레젠테이션을 선택해 주세요.');
  });

  return (
    <div class="presentation-shell">
      <EditorHeader name={snapshot()?.name ?? t('presentationName')} kind="PPTX" nameId="presentation-name" statusId="presentation-status"
        message={busy() ? t('presentationBusy') : message()} status={error() ? 'error' : busy() ? 'pending' : dirty() ? 'dirty' : snapshot() ? 'committed' : 'idle'}
        actions={<>
          <Show when={snapshot() && !snapshot()?.readOnly}>
            <button type="button" class={button} disabled={busy() || dirty() || !snapshot()?.canUndo} onClick={() => void restoreHistory('undo')}>{t('presentationUndo')}</button>
            <button type="button" class={button} disabled={busy() || dirty() || !snapshot()?.canRedo} onClick={() => void restoreHistory('redo')}>{t('presentationRedo')}</button>
          </Show>
          <button type="button" class={button} disabled={busy() || !documentID} onClick={() => void refresh()}>{t('presentationRefresh')}</button>
          <button type="button" class={primary} disabled={!dirty() || busy() || snapshot()?.readOnly} onClick={() => void save()}>{t('presentationSave')}</button>
          <button type="button" class={button} disabled={!snapshot()?.slides.length || dirty() || busy()} onClick={() => setPresenting(true)}>{t('presentationMode')}</button>
          <button type="button" class={button} disabled={!snapshot() || dirty() || busy()} onClick={() => void download()}>{t('presentationDownload')}</button>
          <OfficePrint format="pptx" checkpoint={snapshot} disabled={dirty() || busy()} />
        </>}/>
      <Show when={presenting() && snapshot()} keyed>{deck =>
        <PresentationMode slides={deck.slides} size={deck.slideSize} start={currentSlide()}
          picture={(slide, id) => pictureURL(deck.revision, slide, id)} onClose={() => setPresenting(false)}/>
      }</Show>
      <Show when={error()}><p role="alert" class="bg-red-50 p-3 text-sm text-red-900">{error()}</p></Show>
      <Show when={snapshot()}>{deck => (
        <main class="presentation-desk">
          <nav aria-label={t('slideList')} class="presentation-outline">
            <div class="presentation-outline-head">
              <h2>{t('slideList')}</h2>
              <Show when={!deck().readOnly}>
                <button type="button" class={button} disabled={busy() || !slideOrder().length || dirty()} onClick={() => void changeStructure('append')}>{t('slideAdd')}</button>
              </Show>
            </div>
            <Show when={!deck().readOnly && deck().layouts.length > 0}>
              <label class="mb-2 grid gap-1 text-xs">{t('slideAddLayout')}
                <select aria-label={t('slideAddLayout')} class="min-h-9 min-w-0 rounded-md border border-slate-300 bg-white px-2"
                  disabled={busy() || dirty()}
                  value={deck().layouts.some(layout => layout.id === selectedLayout()) ? selectedLayout() : ''}
                  onChange={event => setSelectedLayout(Number(event.currentTarget.value) || undefined)}>
                  <option value="">{t('slideAddLayoutAutomatic')}</option>
                  <For each={deck().layouts}>{layout =>
                    <option value={layout.id}>{t('slideAddLayoutOption', {
                      layout: layout.name || layout.type || t('slideAddLayoutUnnamed', { number: layout.id }), master: layout.master,
                    })}</option>
                  }</For>
                </select>
              </label>
            </Show>
            <div class="presentation-slides">
              <For each={slideOrder()}>{(number, index) => {
                const item = () => deck().slides[number - 1];
                return <button type="button" class="editor-action presentation-slide-link" aria-label={t('slideNumber', { number: index() + 1 })} aria-current={number === currentSlide() ? 'true' : undefined} onClick={() => navigateSlide(number)}>
                  <Show when={deck().slideSize && item()}>{itemPreview =>
                    <SlidePreview size={deck().slideSize!} objects={itemPreview().objects} groupedObjects={itemPreview().groupedObjects} background={itemPreview().background}
                      text={run => itemPreview().runs[run - 1] ?? ''} picture={id => pictureURL(deck().revision, number, id)}/>
                  }</Show>
                  <span class="presentation-slide-label">
                    <strong>{index() + 1}</strong>
                    <span>{item()?.runs.find(value => value.trim()) || t('slideWithoutText')}</span>
                  </span>
                </button>;
              }}</For>
            </div>
          </nav>
          <Show when={slide()}>
            <section aria-labelledby="slide-layout-heading" class="presentation-stage desk-document-stage">
              <div class="presentation-stage-head">
                <div>
                  <h2 id="slide-layout-heading">{t('slideNumber', { number: shownSlideNumber() })} · {t('slideLayout')}</h2>
                  <p id="placement-help">{t('slideLayoutHint')}{!deck().readOnly && deck().slideSize && Boolean(slide()?.objects.length) && ` ${t('slidePlacementHelp')}`}</p>
                </div>
                <Show when={slideOrder().length > 1 && !deck().readOnly}>
                  <div class="flex flex-wrap gap-2">
                    <button type="button" class={button} disabled={busy() || shownSlideNumber() <= 1} onClick={() => moveSlide(-1)}>{t('slideMoveEarlier')}</button>
                    <button type="button" class={button} disabled={busy() || shownSlideNumber() >= slideOrder().length} onClick={() => moveSlide(1)}>{t('slideMoveLater')}</button>
                    <button type="button" class={button} disabled={busy() || dirty()} onClick={() => void changeStructure('delete')}>{t('slideDelete')}</button>
                  </div>
                </Show>
              </div>
              <Show when={slide()?.canChangeLayout ? slide() : undefined} keyed>{eligible => (
                <form class="mt-3 flex flex-wrap items-end gap-2" onSubmit={event => {
                  event.preventDefault();
                  void changeCurrentLayout(Number(new FormData(event.currentTarget).get('layout')));
                }}>
                  <label class="grid gap-1 text-sm">{t('slideCurrentLayout')}
                    <select name="layout" class="min-h-9 max-w-full rounded-md border border-slate-300 bg-white px-2"
                      disabled={busy() || dirty()} value={eligible.layout}>
                      <For each={deck().layouts.filter(layout => layout.id === eligible.layout || eligible.compatibleLayouts.includes(layout.id))}>{layout =>
                        <option value={layout.id}>{layout.name || layout.type || t('slideAddLayoutUnnamed', { number: layout.id })}</option>
                      }</For>
                    </select>
                  </label>
                  <button type="submit" class={button} disabled={busy() || dirty()}>{t('slideApplyLayout')}</button>
                </form>
              )}</Show>
              <Show when={!deck().readOnly && deck().masterBackgrounds.length > 0}>
                <details class="mt-3 rounded-md border border-slate-200 p-3 text-sm">
                  <summary class="cursor-pointer font-medium">{t('slideMasterBackground')}</summary>
                  <p class="my-2 text-slate-600">{t('slideMasterBackgroundHint')}</p>
                  <Index each={deck().masterBackgrounds}>{item => (
                    <form class="mt-2 flex flex-wrap items-center gap-2" onSubmit={event => {
                      event.preventDefault();
                      const value = new FormData(event.currentTarget).get('color');
                      if (typeof value === 'string') void changeMasterBackground(item().master, value.toUpperCase());
                    }}>
                      <label class="flex flex-wrap items-center gap-2">
                        {t('slideMasterBackgroundColor', { number: item().master })}
                        <input type="color" name="color" class="h-9 w-14 rounded border border-slate-300 bg-white px-1"
                          value={item().color} disabled={busy() || dirty()}/>
                      </label>
                      <button type="submit" class={button} disabled={busy() || dirty()}>{t('slideMasterBackgroundApply')}</button>
                    </form>
                  )}</Index>
                </details>
              </Show>
              <Show when={!deck().readOnly && deck().masterTitleFonts.length > 0}>
                <details class="mt-3 rounded-md border border-slate-200 p-3 text-sm">
                  <summary class="cursor-pointer font-medium">{t('slideMasterTitleFont')}</summary>
                  <p class="my-2 text-slate-600">{t('slideMasterTitleFontHint')}</p>
                  <Index each={deck().masterTitleFonts}>{item => (
                    <form class="mt-2 flex flex-wrap items-end gap-2" onSubmit={event => {
                      event.preventDefault();
                      const family = new FormData(event.currentTarget).get('family');
                      if (typeof family === 'string') void changeMasterTitleFont(item().master, family);
                    }}>
                      <label class="grid min-w-0 gap-1">
                        {t('slideMasterTitleFontFamily', { number: item().master })}
                        <input type="text" name="family" class="min-h-9 w-full rounded-md border border-slate-300 bg-white px-2"
                          value={item().family} disabled={busy() || dirty()} required/>
                      </label>
                      <button type="submit" class={button} disabled={busy() || dirty()}>{t('slideMasterTitleFontApply')}</button>
                    </form>
                  )}</Index>
                </details>
              </Show>
              <Show when={!deck().readOnly && deck().masterTexts.length > 0}>
                <details class="mt-3 rounded-md border border-slate-200 p-3 text-sm">
                  <summary class="cursor-pointer font-medium">{t('slideMasterText')}</summary>
                  <p class="my-2 text-slate-600">{t('slideMasterTextHint')}</p>
                  <Index each={deck().masterTexts}>{item => (
                    <form class="mt-2 flex flex-wrap items-end gap-2" onSubmit={event => {
                      event.preventDefault();
                      const text = new FormData(event.currentTarget).get('text');
                      if (typeof text === 'string') void changeMasterText(item().master, item().id, text);
                    }}>
                      <label class="grid min-w-0 flex-1 gap-1">
                        {t('slideMasterTextBox', { master: item().master, id: item().id })}
                        <Show when={item().name}><span class="truncate text-xs text-slate-600">{item().name}</span></Show>
                        <input type="text" name="text" class="min-h-9 w-full rounded-md border border-slate-300 bg-white px-2"
                          value={item().text} disabled={busy() || dirty()}/>
                      </label>
                      <button type="submit" class={button} disabled={busy() || dirty()}>{t('slideMasterTextApply')}</button>
                    </form>
                  )}</Index>
                </details>
              </Show>
              <Show when={!deck().readOnly && selectedAccent()}>
                <details class="mt-3 rounded-md border border-slate-200 p-3 text-sm">
                  <summary class="cursor-pointer font-medium">{t('slideThemeAccent')}</summary>
                  <p class="my-2 text-slate-600">{t('slideThemeAccentHint')}</p>
                  <form class="flex flex-wrap items-end gap-2" onSubmit={event => {
                    event.preventDefault();
                    const value = new FormData(event.currentTarget).get('color');
                    if (typeof value === 'string') void changeThemeAccent(value.toUpperCase());
                  }}>
                    <label class="grid gap-1">
                      {t('slideThemeAccentSlot')}
                      <select class="min-h-9 max-w-full rounded-md border border-slate-300 bg-white px-2"
                        value={selectedAccentKey()} disabled={busy() || dirty()}
                        onChange={event => setThemeAccentKey(event.currentTarget.value)}>
                        <For each={deck().themeAccents}>{accent =>
                          <option value={accentKey(accent)}>{t('slideThemeAccentOption', { theme: accent.theme, slot: accent.slot.slice(-1) })}</option>
                        }</For>
                      </select>
                    </label>
                    <label class="grid gap-1">
                      {t('slideThemeAccentColor')}
                      <input type="color" name="color" class="h-9 w-14 rounded border border-slate-300 bg-white px-1"
                        value={selectedAccent()?.color} disabled={busy() || dirty()}/>
                    </label>
                    <button type="submit" class={button} disabled={busy() || dirty()}>{t('slideThemeAccentApply')}</button>
                  </form>
                </details>
              </Show>
              <Show when={!deck().readOnly && deck().slideSize}>{size =>
                <AddSlideObject disabled={busy() || dirty()} geometry={defaultObjectPosition(size())} identity={`${deck().revision}:${currentSlide()}`} onChange={authorObject}/>
              }</Show>
              <Show when={deck().slideSize} fallback={<p class="presentation-no-size">{t('slideLayoutUnavailable')}</p>}>{size =>
                <Show when={slide()} keyed>{visible =>
                  <PlacementBoard size={size()} objects={visible.objects} groupedObjects={visible.groupedObjects} background={visible.background} editable={!busy() && !deck().readOnly}
                    selectedID={selectedObject()} label={objectLabel} geometry={geometryValue}
                    text={run => textValue(run, visible.runs[run - 1] ?? '')}
                    picture={id => pictureURL(deck().revision, visible.number, id)} onSelect={setSelectedObject} onChange={stageGeometry}/>
                }</Show>
              }</Show>
            </section>
            <section aria-labelledby="slide-heading" class="presentation-inspector">
              <h2 id="slide-heading" class="font-semibold">{t('slideText', { number: shownSlideNumber() })}</h2>
              <p class="mt-2 text-sm leading-6 text-slate-600">{deck().readOnly ? t('slideReadOnly') : t('slideTextHint')}</p>
              <div class="mt-4 grid gap-3">
                <Index each={slide()?.runs ?? []} fallback={<p class="text-sm text-slate-600">{t('slideNoEditableText')}</p>}>{(text, index) => {
                  const run = index + 1;
                  return <label class="grid gap-1 text-sm text-slate-700">{t('slideTextRun', { number: run })}
                    <input class="min-w-0 rounded-md border border-slate-300 px-3 py-2 focus-visible:outline-2 focus-visible:outline-teal-700" readOnly={deck().readOnly} disabled={busy()} value={textValue(run, text())} maxLength={16384} onInput={event => edit(currentSlide(), run, text(), event.currentTarget.value)}/>
                  </label>;
                }}</Index>
              </div>
              <details class="mt-5 border-t border-slate-200 pt-4">
                <summary class="cursor-pointer font-semibold">{t('slideSpeakerNotes')}</summary>
                <Show when={slide()?.notes} fallback={<p class="mt-2 text-sm text-slate-600">{t('slideSpeakerNotesUnavailable')}</p>}>{notes => <>
                  <p class="mt-2 text-sm text-slate-600">{t(notes().editable ? 'slideSpeakerNotesSave' : 'slideSpeakerNotesReadonly')}</p>
                  <div class="mt-4 grid gap-3">
                    <Index each={notes().runs}>{(text, index) => <label class="grid gap-1 text-sm text-slate-700">
                      {t('slideTextRun', { number: index + 1 })}
                      <input class="min-w-0 rounded-md border border-slate-300 px-3 py-2 focus-visible:outline-2 focus-visible:outline-teal-700"
                        readOnly={!notes().editable} disabled={busy()} value={noteValue(index + 1, text())} maxLength={16384}
                        onInput={event => edit(currentSlide(), index + 1, text(), event.currentTarget.value, true)}/>
                    </label>}</Index>
                  </div>
                </>}</Show>
              </details>
              <Show when={(slide()?.objects.length ?? 0) > 0}>
                <h3 class="mt-6 border-t border-slate-200 pt-4 font-semibold">{t('slideObjectGeometry')}</h3>
                <For each={slide()?.objects}>{object => (
                  <fieldset class="mt-3 rounded-md border border-slate-200 p-3" onFocusIn={() => setSelectedObject(object.id)} disabled={busy() || deck().readOnly}>
                    <legend class="max-w-full px-1 text-sm font-medium break-words">{objectLabel(object)}</legend>
                    <div class="grid grid-cols-2 gap-2">
                      <For each={geometryFields}>{field => (
                        <label class="grid gap-1 text-sm text-slate-700">{t(field.label)} (mm)
                          <input type="number" step="any" class="min-w-0 rounded-md border border-slate-300 px-2 py-2 focus-visible:outline-2 focus-visible:outline-teal-700 disabled:bg-slate-100"
                            disabled={(object.aspectLocked || object.moveOnly) && (field.key === 'cx' || field.key === 'cy')}
                            value={geometryValue(object)[field.key] / emuPerMM}
                            onInput={event => editGeometry(object, field.key, event.currentTarget, false)}
                            onChange={event => editGeometry(object, field.key, event.currentTarget, true)}/>
                        </label>
                      )}</For>
                    </div>
                    <Show when={object.aspectLocked || object.moveOnly}><p class="mt-2 text-xs text-slate-600">{object.moveOnly ? groupText[locale()].hint : t('slideObjectAspectLocked')}</p></Show>
                    <EditSlideObject object={object} disabled={busy() || dirty() || deck().readOnly} onChange={authorObject}/>
                  </fieldset>
                )}</For>
              </Show>
            </section>
          </Show>
        </main>
      )}</Show>
    </div>
  );
}

render(() => <PresentationEditor />, document.getElementById('root')!);
