import { FoloomBrand } from '../brand/brand';
import { RecoveryPanel } from './recovery-panel';
import { recoveryRoute } from '../transport/docx-recovery';
import { CreateDocument } from './create-document';
import { CompareDOCX, comparisonReport } from './compare-docx';
import type { CreatedDocumentKind } from './document-names';
import { LocaleSelect } from '../i18n/locale-select';
import { StatusPanel } from '../ui/status-panel';
import { problemMessage } from '../ui/messages';
import { t, localizeMessage, locale } from '../i18n';
import { For, Show, createSignal, onCleanup, onMount } from 'solid-js';
import { z } from 'zod';
import { buttonClass, primaryButtonClass, quietButtonClass } from '../ui/editor-chrome';

const documentSchema = z.object({ id: z.string().regex(/^[a-zA-Z0-9-]+$/), name: z.string(), path: z.string(), kind: z.enum(['xlsx', 'docx', 'pptx']), uploaded: z.boolean().optional(),origin:z.enum(['path','upload','new','copy','recovery']).optional() });
const listSchema = z.object({ documents: z.array(documentSchema).max(8), maxOpen: z.number().int().positive().max(8) });
const stateSchema = z.object({ type: z.enum(['workspace:state', 'workspace:checked']), id: z.string(), message: z.string(), dirty: z.boolean(), busy: z.boolean(), request: z.string().optional() });
type OpenDocument = z.infer<typeof documentSchema>;
type EditorState = z.infer<typeof stateSchema>;
const recentKey = 'document-workspace:recent:v1';
const recentSchema = z.array(z.string().max(4096)).max(10);

async function request(path: string, init?: RequestInit): Promise<unknown> {
  const response = await fetch(path, { ...init, credentials: 'same-origin', cache: 'no-store' });
  if (response.status === 204) return undefined;
  const body: unknown = await response.json();
  if (!response.ok) {
    const error = z.object({ error: z.string() }).safeParse(body);
    throw new Error(error.success ? error.data.error : t('theFileOperationFailed'));
  }
  return body;
}

export function WorkspaceApp() {
  const [documents, setDocuments] = createSignal<OpenDocument[]>([]);
  const [active, setActive] = createSignal('');
  const [visited, setVisited] = createSignal(new Set<string>());
  const [states, setStates] = createSignal<Record<string, EditorState>>({});
  const [toolsOpen, setToolsOpen] = createSignal(false);
  const [paths, setPaths] = createSignal('');
  const [recent, setRecent] = createSignal<string[]>([]);
  const [opening, setOpening] = createSignal(false);
  const [error, setError] = createSignal('');
  const [confirmClose, setConfirmClose] = createSignal<OpenDocument>();
  const [closing, setClosing] = createSignal('');
  const [checking, setChecking] = createSignal('');
  let fileInput: HTMLInputElement | undefined;
  const frames = new Map<string, HTMLIFrameElement>();
  let pending: { id: string; request: string; discard: boolean; timer: ReturnType<typeof setTimeout> } | undefined;
  let sequence = 0;
  let mutationVersion = 0;
  let disposed = false;
  let polling = false;
  const syncVisibility = () => {
    for (const [id, frame] of frames) { frame.contentWindow?.postMessage({ type: 'workspace:visibility', active: active() === id }, window.location.origin); frame.contentWindow?.postMessage({ type: 'workspace:locale', locale: locale() }, window.location.origin); }
  };
  const focusActiveTab = () => document.getElementById(`tab-${active()}`)?.focus({ preventScroll: true });
  const select = (id: string) => {
    const fromTools = document.activeElement?.closest('#workspace-file-tools');
    setVisited(previous => new Set([...previous, id]));
    setActive(id);
    queueMicrotask(() => {
      syncVisibility();
      const tab = document.getElementById(`tab-${id}`);
      tab?.scrollIntoView?.({ block: 'nearest', inline: 'nearest' });
      if (fromTools && !fromTools.getClientRects().length) focusActiveTab();
    });
  };
  const finishOpening = (startedEmpty: boolean) => {
    if (disposed) return;
    setOpening(false);
    if (startedEmpty && active() && document.activeElement === document.body &&
      !document.getElementById('workspace-file-tools')?.getClientRects().length) {
      focusActiveTab();
    }
  };
  const remember = (path: string) => {
    const next = [path, ...recent().filter(item => item !== path)].slice(0, 10);
    setRecent(next);
    try { localStorage.setItem(recentKey, JSON.stringify(next)); } catch { /* File opening remains usable without local storage. */ }
  };
  const refresh = async () => {
    if (polling || opening() || closing()) return;
    const version = mutationVersion;
    polling = true;
    try {
      const result = listSchema.parse(await request('/api/documents'));
      if (disposed || version !== mutationVersion) return;
      // Preserve object identity and mounted editors, including local drafts if
      // another window has closed a server session. Never silently discard them.
      setDocuments(previous => [...previous, ...result.documents.filter(item => !previous.some(existing => existing.id === item.id))]);
      if (!active() && result.documents.length) {
        const initial = new URLSearchParams(window.location.search).get('document');
        select(result.documents.find(item => item.id === initial)?.id ?? result.documents[0]!.id);
      }
    } catch (problem) { if (!disposed) setError(problem instanceof Error ? problem.message : t('openFilesCouldNotBeChecked')); }
    finally { polling = false; }
  };
  const openFiles = async (input = paths()) => {
    if (opening()) return;
    const startedEmpty = !documents().length;
    setOpening(true); mutationVersion++; setError('');
    const entries = input.split('\n').map(path => path.trim()).filter(Boolean);
    try {
      for (const path of entries) {
        const opened = documentSchema.parse(await request('/api/documents', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ path }) }));
        if (disposed) return;
        setDocuments(previous => previous.some(item => item.id === opened.id) ? previous : [...previous, opened]);
        select(opened.id); remember(opened.path);
      }
      setPaths('');
    } catch (problem) { if (!disposed) setError(problem instanceof Error ? problem.message : t('theFileCouldNotBeOpened')); }
    finally { finishOpening(startedEmpty); }
  };
  const uploadFiles = async (files: File[]) => {
    if (opening() || !files.length) return;
    if (files.length + documents().length > 8) { setError(t('openLimit')); return; }
    if (files.some(file => !/\.(xlsx|docx|pptx)$/i.test(file.name) || !file.size || file.size > (/\.(docx|pptx)$/i.test(file.name) ? 32 : 100) * 1024 * 1024)) { setError(t('fileSelectionInvalid')); return; }
    const startedEmpty = !documents().length;
    setOpening(true); mutationVersion++; setError('');
    try {
      for (const file of files) {
        const form = new FormData(); form.append('file', file, file.name);
        const opened = documentSchema.parse(await request('/api/documents/upload', { method: 'POST', body: form }));
        if (disposed) return;
        setDocuments(previous => [...previous, opened]); select(opened.id);
      }
    } catch (problem) { if (!disposed) setError(problem instanceof Error ? problem.message : t('theFileCouldNotBeOpened')); }
    finally { finishOpening(startedEmpty); }
  };
  const activeDOCX = () => documents().find(item => item.id === active() && item.kind === 'docx');
  const createDocument=async(name:string, kind:CreatedDocumentKind, copySource?:OpenDocument):Promise<boolean>=>{
    if(opening())return false;setOpening(true);mutationVersion++;setError('');
    try{
      let payload: {name: string; sessionId?: string; baseRevision?: number} = {name};
      if (copySource) {
        const session = z.object({id: z.literal(copySource.id), revision: z.number().int().positive()})
          .parse(await request(`/api/docx?document=${encodeURIComponent(copySource.id)}`));
        payload = {name, sessionId: session.id, baseRevision: session.revision};
      }
      const opened=documentSchema.parse(await request(copySource ? '/api/documents/copy-docx' : `/api/documents/new-${kind}`,{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(payload)}));
      if(disposed)return false;setDocuments(previous=>[...previous,opened]);select(opened.id);return true;
    }catch(problem){if(!disposed)setError(problem instanceof Error?problem.message:t('theFileOperationFailed'));return false;}
    finally{if(!disposed)setOpening(false);}
  };
  const compareDOCX = async (original: string, revised: string, name: string) => {
    if (opening()) return;
    setOpening(true); mutationVersion++; setError('');
    try {
      const committedRevision = async (id: string) => {
        const snapshot = z.object({ id: z.literal(id), revision: z.number().int().positive() })
          .parse(await request(`/api/docx?document=${encodeURIComponent(id)}`));
        return { sessionId: snapshot.id, baseRevision: snapshot.revision };
      };
      const [left, right] = await Promise.all([committedRevision(original), committedRevision(revised)]);
      const result = z.object({ document: documentSchema, report: comparisonReport }).parse(await request('/api/documents/compare-docx', {
        method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ original: left, revised: right, name }),
      }));
      if (disposed) return;
      setDocuments(previous => [...previous, result.document]);
      select(result.document.id);
      return result.report;
    } catch (problem) { if (!disposed) setError(problem instanceof Error ? problem.message : t('theFileOperationFailed')); }
    finally { if (!disposed) setOpening(false); }
  };
  const openRecovery = async (id: string): Promise<boolean> => {
    if (opening()) return false;
    setOpening(true); mutationVersion++; setError('');
    try {
      const opened = documentSchema.parse(await request(`${recoveryRoute}/${encodeURIComponent(id)}/open`, { method: 'POST' }));
      if (disposed) return false;
      setDocuments(previous => [...previous, opened]); select(opened.id);
      queueMicrotask(() => document.getElementById(`tab-${opened.id}`)?.focus());
      return true;
    } catch (problem) {
      if (!disposed) setError(problem instanceof Error ? problem.message : t('theFileOperationFailed'));
      return false;
    } finally { if (!disposed) setOpening(false); }
  };
  const clearPending = () => { if (pending) clearTimeout(pending.timer); pending = undefined; setChecking(''); };
  const close = async (item: OpenDocument) => {
    if (closing()) return;
    setClosing(item.id); mutationVersion++; setError('');
    try {
      const response = await fetch(`/api/documents/${encodeURIComponent(item.id)}`, { method: 'DELETE', credentials: 'same-origin' });
      if (!response.ok && response.status !== 404) throw new Error(t('theFileCouldNotBeClosedTryAgain'));
      if (disposed) return;
      const remaining = documents().filter(candidate => candidate.id !== item.id);
      setDocuments(remaining); frames.delete(item.id); setConfirmClose(undefined);
      setStates(previous => { const next = { ...previous }; delete next[item.id]; return next; });
      setVisited(previous => { const next = new Set(previous); next.delete(item.id); return next; });
      if (active() === item.id) select(remaining[0]?.id ?? '');
      queueMicrotask(() => document.getElementById(active() ? `tab-${active()}` : 'workspace-file-picker')?.focus());
    } catch (problem) { if (!disposed) setError(problem instanceof Error ? problem.message : t('theFileCouldNotBeClosed')); }
    finally { if (!disposed) setClosing(''); }
  };
  const promptForClose = (item: OpenDocument) => {
    setConfirmClose(item);
    queueMicrotask(() => document.getElementById('workspace-close')?.focus());
  };
  const checkClose = (item: OpenDocument, save = false, discard = false) => {
    if (pending || closing()) return;
    const frame = frames.get(item.id);
    if (!frame) {
      if (item.uploaded && !discard) promptForClose(item);
      else void close(item);
      return;
    }
    const requestID = String(++sequence);
    setChecking(item.id); setError('');
    pending = { id: item.id, request: requestID, discard, timer: setTimeout(() => { clearPending(); setError(t('theEditorStateCouldNotBeCheckedCheck')); }, 15000) };
    frame.contentWindow?.postMessage({ type: 'workspace:check', request: requestID, save }, window.location.origin);
  };
  const message = (event: MessageEvent) => {
    if (event.origin !== window.location.origin || !event.source) return;
    const parsed = stateSchema.safeParse(event.data);
    if (!parsed.success || frames.get(parsed.data.id)?.contentWindow !== event.source) return;
    const value = parsed.data;
    frames.get(value.id)?.contentWindow?.postMessage({ type: 'workspace:visibility', active: active() === value.id }, window.location.origin);
    frames.get(value.id)?.contentWindow?.postMessage({ type: 'workspace:locale', locale: locale() }, window.location.origin);
    setStates(previous => ({ ...previous, [value.id]: value }));
    if (value.type !== 'workspace:checked' || pending?.id !== value.id || pending.request !== value.request) return;
    const discard = pending.discard;
    clearPending();
    const item = documents().find(item => item.id === value.id);
    if (!item) return;
    if (value.busy) { setError(t('theFileIsSavingOrLoadingWaitUntil')); return; }
    if ((value.dirty || item.uploaded) && !discard) { promptForClose(item); return; }
    void close(item);
  };
  const beforeUnload = (event: BeforeUnloadEvent) => {
    if (Object.values(states()).some(state => state.dirty || state.busy)) { event.preventDefault(); event.returnValue = ''; }
  };
  const cancelClose = () => {
    const id = confirmClose()?.id;
    setConfirmClose(undefined);
    if (id) document.getElementById(`close-tab-${id}`)?.focus({ preventScroll: true });
  };
  const keydown = (event: KeyboardEvent) => { if (event.key === 'Escape' && confirmClose()) { event.preventDefault(); cancelClose(); } };
  const tabKey = (event: KeyboardEvent, index: number) => {
    const length = documents().length;
    const next = event.key === 'ArrowRight' ? (index + 1) % length : event.key === 'ArrowLeft' ? (index + length - 1) % length : event.key === 'Home' ? 0 : event.key === 'End' ? length - 1 : -1;
    if (next < 0) return;
    event.preventDefault(); const id = documents()[next]!.id; select(id); document.getElementById(`tab-${id}`)?.focus();
  };
  onMount(() => {
    try { const saved = recentSchema.safeParse(JSON.parse(localStorage.getItem(recentKey) ?? '[]')); if (saved.success) setRecent(saved.data); } catch { /* Ignore unavailable or malformed local history. */ }
    window.addEventListener('message', message); window.addEventListener('beforeunload', beforeUnload); window.addEventListener('keydown', keydown);
    void refresh();
  });
  const timer = setInterval(() => { void refresh(); }, 4000);
  onCleanup(() => { disposed = true; clearPending(); clearInterval(timer); window.removeEventListener('message', message); window.removeEventListener('beforeunload', beforeUnload); window.removeEventListener('keydown', keydown); });
  return <div class="workspace-shell" data-has-documents={Boolean(documents().length)} data-tools-open={toolsOpen()}>
    <header class="workspace-masthead">
      <h1 class="workspace-brand"><FoloomBrand/><span>{t('workspace')}</span></h1>
      <div class="flex min-w-0 items-center gap-2">
        <button type="button" class={`workspace-tools-toggle ${buttonClass}`} aria-expanded={toolsOpen()} aria-controls="workspace-file-tools" onClick={() => setToolsOpen(!toolsOpen())}>{t('fileTools')}</button>
        <LocaleSelect/>
      </div>
    </header>
    <div class="workspace-frame">
      <aside id="workspace-file-tools" class="workspace-file-tools" aria-labelledby="file-tools-heading">
        <h2 id="file-tools-heading">{t('fileTools')}</h2>
        <input ref={fileInput} id="workspace-file-input" type="file" accept=".xlsx,.docx,.pptx" multiple class="hidden" disabled={opening() || documents().length >= 8} onChange={event => { const files = [...event.currentTarget.files ?? []]; event.currentTarget.value = ''; void uploadFiles(files); }}/>
        <button id="workspace-file-picker" type="button" class={`${primaryButtonClass} workspace-open-file`} disabled={opening() || documents().length >= 8} onClick={() => fileInput?.click()}>{opening() ? t('opening') : t('chooseLocalFiles')}</button>
        <p class="workspace-rail-hint">{t('workingCopyHint')}</p>
        <div class="workspace-create">
          <CreateDocument onHiddenOpener={focusActiveTab} onOpen={()=>setError('')} names={documents().map(item=>item.name)} busy={opening()} disabled={opening()||documents().length>=8} error={error()} onCreate={name=>createDocument(name,'docx')}/>
          <CreateDocument kind="xlsx" onHiddenOpener={focusActiveTab} onOpen={()=>setError('')} names={documents().map(item=>item.name)} busy={opening()} disabled={opening()||documents().length>=8} error={error()} onCreate={name=>createDocument(name,'xlsx')}/>
          <CreateDocument kind="pptx" onHiddenOpener={focusActiveTab} onOpen={()=>setError('')} names={documents().map(item=>item.name)} busy={opening()} disabled={opening()||documents().length>=8} error={error()} onCreate={name=>createDocument(name,'pptx')}/>
          <Show when={activeDOCX()} keyed>{source=><CreateDocument copy onHiddenOpener={focusActiveTab} onOpen={()=>setError('')} names={documents().map(item=>item.name)} busy={opening()} disabled={opening()||documents().length>=8} error={error()} onCreate={name=>createDocument(name,'docx',source)}/>}</Show>
          <Show when={documents().filter(item => item.kind === 'docx').length >= 2}>
            <CompareDOCX documents={documents().filter(item => item.kind === 'docx')} names={documents().map(item => item.name)}
              active={active()} busy={opening()} disabled={opening() || documents().length >= 8} error={error()}
              onOpen={() => setError('')} onHiddenOpener={focusActiveTab} onCompare={compareDOCX}/>
          </Show>
        </div>
        <div class="workspace-file-options">
          <details>
            <summary class={quietButtonClass}>{t('openByPath')}</summary>
            <form class="mt-2 grid gap-2 pb-2" onSubmit={event => { event.preventDefault(); void openFiles(); }}>
        <label class="min-w-0 flex-1 text-xs text-slate-600" for="workspace-paths">{t('paths')} <span class="text-slate-400">{t('pathsHint')}</span><textarea id="workspace-paths" rows={1} value={paths()} onInput={event => setPaths(event.currentTarget.value)} placeholder="/absolute/path/document.xlsx" class="mt-1 block min-h-11 w-full resize-y rounded-md border border-slate-300 px-3 py-2 text-sm focus-visible:outline-2 focus-visible:outline-teal-700"/></label>
        <button type="submit" class={primaryButtonClass} disabled={opening() || !paths().trim()}>{opening() ? t('opening') : t('openFiles')}</button>
      </form></details>
          <RecoveryPanel full={opening() || documents().length >= 8} onOpen={openRecovery}/>
        </div>
        <section class="workspace-recent" aria-labelledby="recent-heading">
          <h2 id="recent-heading">{t('recent')}</h2>
          <Show when={recent().length} fallback={<p class="workspace-rail-hint">{t('noRecent')}</p>}>
            <ul><For each={recent()}>{path => <li><button type="button" class="editor-action" title={path} disabled={opening()} onClick={() => void openFiles(path)}>
              <span>{path.split('/').at(-1)}</span><small>{path}</small>
            </button></li>}</For></ul>
            <button type="button" class={quietButtonClass} onClick={() => {
              setRecent([]);
              try { localStorage.removeItem(recentKey); } catch { /* History remains cleared for this session. */ }
            }}>{t('clearHistory')}</button>
          </Show>
        </section>
      </aside>
      <div class="workspace-pane">
      <Show when={error()}><StatusPanel id="workspace-error" danger panel={{ title: t('operationFailed'), message: problemMessage(error()), details: error(), dismissible: true }} onDismiss={() => setError('')}/></Show>
      <Show when={confirmClose()}>{item => <section id="workspace-close" tabindex={-1} role="region" aria-label={t('confirmClosingFile')} class="shrink-0 border-b border-amber-200 bg-amber-50 p-4 text-sm"><p>{item().uploaded ? t('closeWorkingCopyWarning', { name: item().name }) : t('closeWarning', { name: item().name })}</p><div class="mt-2 flex flex-wrap gap-2"><Show when={item().kind !== 'xlsx' && !item().uploaded}><button class={primaryButtonClass} disabled={Boolean(checking() || closing())} onClick={() => checkClose(item(), true)}>{t('saveAndClose')}</button></Show><button class={buttonClass} disabled={Boolean(checking() || closing())} onClick={() => checkClose(item(), false, true)}>{item().uploaded ? t('closeWorkingCopy') : t('discardInputAndClose')}</button><button class={buttonClass} onClick={() => { select(item().id); setConfirmClose(undefined); focusActiveTab(); }}>{t('returnToDocument')}</button><button class={quietButtonClass} onClick={cancelClose}>{t('cancel')}</button></div></section>}</Show>
        <Show when={documents().length}>
          <div role="tablist" aria-label={t('openDocuments')} class="workspace-tabs">
            <For each={documents()}>{(item, index) =>
              <div class="workspace-tab" data-selected={active() === item.id}>
                <button id={`tab-${item.id}`} role="tab" aria-selected={active() === item.id} aria-controls={`panel-${item.id}`} tabindex={active() === item.id ? 0 : -1} class="editor-action workspace-tab-label" title={item.path} onClick={() => select(item.id)} onKeyDown={event => tabKey(event, index())}>
                  <strong>{item.name}</strong>
                  <small>{item.origin === 'new' ? t('newDocumentCopy') : item.uploaded ? t('workingCopy') : item.path.split('/').at(-2)}<Show when={active() !== item.id && (states()[item.id]?.dirty || states()[item.id]?.busy)}> · {localizeMessage(states()[item.id]?.message ?? '')}</Show></small>
                </button>
                <button id={`close-tab-${item.id}`} aria-label={t('closeNamed', { name: item.name })} class="editor-action workspace-tab-close" disabled={Boolean(checking() || closing())} onClick={() => checkClose(item)}>×</button>
              </div>
            }</For>
          </div>
        </Show>
        <main class="workspace-main">
          <Show when={!documents().length}>
            <div class="workspace-welcome">
              <div class="workspace-welcome-copy">
                <h2>{t('workbenchWelcome')}</h2>
                <p>{t('workbenchStart')}</p>
              </div>
              <dl class="workspace-formats">
                <div><dt>DOCX</dt><dd>{t('workbenchDOCX')}</dd></div>
                <div><dt>XLSX</dt><dd>{t('workbenchXLSX')}</dd></div>
                <div><dt>PPTX</dt><dd>{t('workbenchPPTX')}</dd></div>
              </dl>
            </div>
          </Show>
        <For each={documents()}>{item => <section id={`panel-${item.id}`} role="tabpanel" aria-labelledby={`tab-${item.id}`} aria-hidden={active() !== item.id} class="absolute inset-0" style={{ visibility: active() === item.id ? 'visible' : 'hidden', 'pointer-events': active() === item.id ? 'auto' : 'none' }}><Show when={visited().has(item.id)}><iframe data-document-editor allowfullscreen={item.kind === 'pptx'} ref={frame => frames.set(item.id, frame)} onLoad={syncVisibility} title={t('editNamed', { name: item.name })} class="h-full w-full border-0 bg-white" src={`${item.kind === 'xlsx' ? '/' : `/${item.kind}`}?document=${encodeURIComponent(item.id)}&embedded=1`}/></Show></section>}</For>
        </main>
      </div>
    </div>
  </div>;
}
