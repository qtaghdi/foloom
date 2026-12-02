import { parseClipboardHTML, parseListClipboardTemplate, clipboardHTML, type PasteMode, type ClipboardParagraph, type ListClipboard } from './clipboard';
import type { Snapshot, Run, TextOperation } from './contracts';
import { readTextSelection, restoreTextSelection, targetTextSelection, type TextSelection } from './selection';
import { validateRunText } from './validation';

type InputCallbacks = {
  listLevel?: (selection:TextSelection, delta:number)=>boolean;
  history: (direction: 'undo' | 'redo') => void;
  snapshot: () => Snapshot; saving: () => boolean;
  edit: (operation: TextOperation, selection?: TextSelection) => void;
  replace: (selection: TextSelection, text: string, inline?: boolean, paragraphBreak?: boolean) => boolean;
  delete: (selection: TextSelection, direction: 'backward' | 'forward', word: boolean) => boolean;
  moveBodyParagraph?: (direction: -1 | 1, selection: TextSelection) => boolean;
  composition: (active: boolean) => void;
  refresh: (selection: TextSelection) => void;
  text: (selection: TextSelection) => string | undefined;
  focus: (run: Run) => void;
  pasteMode: () => PasteMode;
  pasteRich: (selection: TextSelection, paragraphs: ClipboardParagraph[]) => boolean;
  richText: (selection: TextSelection) => ClipboardParagraph[] | undefined;
  listClipboard?: ListClipboard;
  notice: (message: 'protected' | 'invalid' | 'clipboard' | '') => void;
};

const localListType = 'application/x-foloom-docx-list';
const listTemplateType = 'application/x-foloom-docx-list-template';

// Native selection and within-run text input remain browser-owned. Structural
// edits cross formatting boundaries through the same revision-safe draft model.
// Composition owns the DOM until its final text is applied once at compositionend.
export function continuousInput(root: () => HTMLElement, callbacks: InputCallbacks) {
  let composition: TextSelection | undefined;
  let softBreak = false;
  let composed = false;
  let plainPaste = false;
  let nativeBefore: TextSelection | undefined;
  const eligible = (event: Event) => !(event.target as Element | null)?.closest('textarea, button, input, select');
  const selection = () => readTextSelection(root());
  const apply = (range: TextSelection | undefined, text: string, inline = false, paragraphBreak = false) => {
    if (!range || !callbacks.replace(range, text, inline, paragraphBreak)) { callbacks.notice('protected'); return false; }
    callbacks.notice(''); return true;
  };
  const runs = () => callbacks.snapshot().blocks.flatMap(block => (block.type === 'paragraph' ? [block.paragraph] : block.rows.flatMap(r => r.cells.flatMap(c => c.paragraphs)))
    .flatMap(p => p.runs.map(run => ({ run, type: block.type === 'paragraph' ? 'replace_run_text' as const : 'replace_cell_text' as const }))));
  const sync = () => {
    const current = new Map(runs().map(item => [item.run.id, item]));
    for (const span of root().querySelectorAll<HTMLElement>('[data-docx-run]')) {
      const item = current.get(span.dataset.docxRun!); if (!item) continue;
      const text = span.textContent ?? '';
      if (text) span.querySelector('[data-docx-empty]')?.remove();
      if (text !== item.run.text) callbacks.edit({ type: item.type, targetId: item.run.id, expectedText: item.run.text, text }, nativeBefore);
      if (validateRunText(text)) callbacks.notice('invalid');
    }
    nativeBefore = undefined;
    const range = selection(); const focused = range && current.get(range.focus.runId);
    if (focused) callbacks.focus(focused.run);
  };
  const moveTableCaret = (range: TextSelection, backwards: boolean): boolean => {
    if (range.anchor.runId !== range.focus.runId || range.anchor.offset !== range.focus.offset) return false;
    for (const block of callbacks.snapshot().blocks) {
      if (block.type !== 'table' || !block.tableEditable) continue;
      const cells = block.rows.flatMap(row => row.cells);
      const cellIndex = cells.findIndex(cell => cell.paragraphs.some(paragraph =>
        paragraph.runs.some(run => run.id === range.focus.runId)));
      if (cellIndex < 0) continue;
      const next = cells[cellIndex + (backwards ? -1 : 1)];
      const run = next?.paragraphs.flatMap(paragraph => paragraph.runs).find(item => item.editable);
      if (!run) return false;
      const point = {runId:run.id, offset:0};
      if (!restoreTextSelection(root(), {anchor:point,focus:point})) return false;
      callbacks.focus(run);
      return true;
    }
    return false;
  };
  return {
    keydown(event: KeyboardEvent) {
      plainPaste = false;
      if (!eligible(event) || composition || event.isComposing || callbacks.saving()) return;
      const range = selection(); if (!range) return;
      if (event.key === 'Tab' && !event.ctrlKey && !event.metaKey && !event.altKey && moveTableCaret(range,event.shiftKey)) {
        event.preventDefault();
        return;
      }
      plainPaste = !event.defaultPrevented && event.shiftKey && !event.altKey && (event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'v';
      softBreak = event.key === 'Enter' && event.shiftKey;
      if (event.key === 'Tab' && !event.altKey && !event.ctrlKey && !event.metaKey && callbacks.listLevel?.(range,event.shiftKey?-1:1)) { event.preventDefault(); return; }
      if (event.key === 'Enter') { event.preventDefault(); apply(range, '\n', softBreak, !softBreak); return; }
      if (event.key === 'Backspace' || event.key === 'Delete') {
        event.preventDefault(); callbacks.delete(range, event.key === 'Backspace' ? 'backward' : 'forward', event.altKey || event.ctrlKey); return;
      }
      if (event.altKey && event.shiftKey && !event.ctrlKey && !event.metaKey && (event.key === 'ArrowUp' || event.key === 'ArrowDown')) {
        event.preventDefault();
        callbacks.notice(callbacks.moveBodyParagraph?.(event.key === 'ArrowUp' ? -1 : 1, range) ? '' : 'protected');
      }
    },
    beforeinput(event: InputEvent) {
      if (!eligible(event) || callbacks.saving() || !event.cancelable) return;
      if (composition || event.isComposing) return;
      if (event.inputType.includes('Composition') || composed && event.inputType === 'insertText') { event.preventDefault(); composed = false; return; }
      if (event.inputType === 'historyUndo' || event.inputType === 'historyRedo') { event.preventDefault(); callbacks.history(event.inputType === 'historyUndo' ? 'undo' : 'redo'); return; }
      const target = event.getTargetRanges?.()[0];
      const range = target ? targetTextSelection(root(), target) : selection();
      if (!range) { event.preventDefault(); return; }
      if (event.inputType === 'insertText' || event.inputType === 'insertReplacementText') {
        const text = event.data ?? '';
        if (validateRunText(text)) { event.preventDefault(); callbacks.notice('invalid'); return; }
        if (event.inputType === 'insertText' && text) {
          // Chromium can normalize a collapsed target range into a neighboring
          // text run when the visible caret is inside an empty formatted run.
          const caret = selection();
          if (caret && caret.anchor.runId === caret.focus.runId && caret.anchor.offset === 0 && caret.focus.offset === 0) {
            const empty = runs().find(({run}) => run.id === caret.focus.runId && run.editable && !run.text);
            if (empty) {
              event.preventDefault();
              callbacks.edit({type:empty.type,targetId:empty.run.id,expectedText:'',text},caret);
              const end = {runId:empty.run.id,offset:text.length};
              callbacks.refresh({anchor:end,focus:end});
              callbacks.notice('');
              return;
            }
          }
        }
        if (range.anchor.runId === range.focus.runId) {
          // Empty spans may have a BR placeholder rather than a text node.
          // Normalize that position before letting the browser insert text.
          nativeBefore = range;
          const actual = root().ownerDocument.getSelection()?.anchorNode;
          if (actual?.nodeType !== Node.TEXT_NODE) restoreTextSelection(root(), range);
          return;
        }
        event.preventDefault(); apply(range, text); return;
      }
      if (event.inputType === 'insertParagraph' || event.inputType === 'insertLineBreak') {
        event.preventDefault(); apply(range, '\n', softBreak, event.inputType === 'insertParagraph' && !softBreak); softBreak = false; return;
      }
      if (event.inputType.startsWith('delete')) {
        event.preventDefault(); callbacks.delete(range, event.inputType.endsWith('Forward') ? 'forward' : 'backward', event.inputType.includes('Word')); return;
      }
      event.preventDefault();
    },
    input(event: InputEvent) { if (eligible(event) && !composition && !event.isComposing) sync(); },
    compositionstart(event: CompositionEvent) {
      if (!eligible(event) || callbacks.saving()) return;
      composition = selection(); if (composition) callbacks.composition(true);
    },
    compositionend(event: CompositionEvent) {
      if (!composition) return;
      const original = composition; composition = undefined;
      if (!event.data || !apply(original, event.data)) callbacks.refresh(original);
      composed = true; queueMicrotask(() => { composed = false; });
      callbacks.composition(false);
    },
    endPasteShortcut() { plainPaste = false; },
    paste(event: ClipboardEvent) {
      const pasteAsPlain = plainPaste;
      plainPaste = false;
      if (!eligible(event)) return;
      event.preventDefault(); if (callbacks.saving() || composition) return;
      const range=selection();if (!range || !event.clipboardData) return;
      const html=event.clipboardData.getData('text/html');
      const text=event.clipboardData.getData('text/plain');
      const keepFormatting = !pasteAsPlain && callbacks.pasteMode()==='basic';
      const token = keepFormatting && callbacks.listClipboard ? event.clipboardData.getData(localListType) : '';
      if (token && callbacks.listClipboard?.paste(range, token, text)) { callbacks.notice(''); return; }
      const rich=keepFormatting && html ? parseClipboardHTML(html,root().ownerDocument) : undefined;
      if (rich) {
        const template = parseListClipboardTemplate(event.clipboardData.getData(listTemplateType), text, rich);
        if (template && callbacks.listClipboard?.pasteTemplate(range, token, template.template, template.paragraphs)) {
          callbacks.notice(''); return;
        }
        if (!callbacks.pasteRich(range,rich.paragraphs)) callbacks.notice('protected');
        else callbacks.notice(rich.stripped || token ? 'clipboard' : '');
        return;
      }
      if (!text) {callbacks.notice('clipboard');return;}
      if (apply(range,text.replace(/\r\n?/g,'\n')) && keepFormatting && (html || token)) callbacks.notice('clipboard');
    },
    copy(event: ClipboardEvent) {
      if (!eligible(event)) return;
      const native=root().ownerDocument.getSelection();
      if (native?.rangeCount && native.getRangeAt(0).cloneContents().querySelector('textarea,[data-docx-text]')) return;
      const range=selection(),text=range && callbacks.text(range);
      if (!range || !text || !event.clipboardData) return;
      event.preventDefault();
      try {
        const rich=callbacks.richText(range);
        if (rich) event.clipboardData.setData('text/html',clipboardHTML(rich));
        event.clipboardData.setData('text/plain',text);
      } catch {callbacks.notice('clipboard');}
      try {
        const list = callbacks.listClipboard?.copy(range, text);
        if (list) event.clipboardData.setData(localListType, list.token);
        if (list?.template) event.clipboardData.setData(listTemplateType, JSON.stringify(list.template));
      } catch { /* Standard clipboard formats remain available. */ }
    },
    cut(event: ClipboardEvent) {
      if (!eligible(event)) return;
      event.preventDefault(); if (callbacks.saving() || composition || !event.clipboardData) return;
      const range=selection(),text=range && callbacks.text(range);
      if (!range || !text) return;
      // Write both formats successfully before changing the source draft.
      try {
        const rich=callbacks.richText(range);
        if (rich) event.clipboardData.setData('text/html',clipboardHTML(rich));
        event.clipboardData.setData('text/plain',text);
        apply(range,'');
      } catch {callbacks.notice('clipboard');}
    },
    drop(event: DragEvent) { if (eligible(event)) event.preventDefault(); },
    focus() {
      const range = selection(); const run = range && runs().find(item => item.run.id === range.focus.runId)?.run;
      if (run) callbacks.focus(run);
    },
  };
}
