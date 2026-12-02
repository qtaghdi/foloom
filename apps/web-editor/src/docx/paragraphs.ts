import type { Paragraph, Snapshot } from './contracts';
import { isTextBoundary, type TextPoint, type TextSelection } from './selection';

export function paragraphs(snapshot: Snapshot) {
  return snapshot.blocks.flatMap((block, index) => block.type === 'paragraph'
    ? [{ key: `${index}`, label: `본문 문단 ${index + 1}`, paragraph: block.paragraph }]
    : block.rows.flatMap((row, r) => row.cells.flatMap((cell, c) => cell.paragraphs.map((paragraph, p) => ({
        key: `${index}-${r}-${c}-${p}`, label: `표 ${r + 1}행 ${c + 1}열`, paragraph,
      })))));
}

export function restoreAnchoredPoint(previous: Snapshot, next: Snapshot, point: TextPoint, unchangedTextOnly = false): TextPoint | null | undefined {
  if (previous.id!==next.id) return null;
  const previousParagraphs=paragraphs(previous);
  const source=previousParagraphs.find(({paragraph})=>paragraph.runs.some(run=>run.id===point.runId))?.paragraph;
  if (!source?.anchor) return undefined;
  if (previousParagraphs.filter(({paragraph})=>paragraph.anchor===source.anchor).length!==1) return undefined;
  const targets=paragraphs(next).filter(({paragraph})=>paragraph.anchor===source.anchor);
  if (targets.length!==1) return null;
  const target=targets[0]!.paragraph;
  const index=source.runs.findIndex(run=>run.id===point.runId);
  const changedBoundaries=source.runs.length!==target.runs.length||
    source.runs.some((run,i)=>run.text.length!==target.runs[i]?.text.length);
  const sameText = (unchangedTextOnly || changedBoundaries) &&
    source.runs.map(run=>run.text).join('')===target.runs.map(run=>run.text).join('');
  if (unchangedTextOnly && !sameText) return null;
  if (changedBoundaries && sameText) {
    if (!source.runs.every(run=>run.editable) || !target.runs.every(run=>run.editable)) {
      if (unchangedTextOnly) return null;
    } else {
      return restoreAcrossTextRuns(source, target, point, index);
    }
  }
  const run=target.runs[Math.min(index,target.runs.length-1)];
  if (!run?.editable) return null;
  return {runId:run.id,offset:Math.min(point.offset,run.text.length)};
}

function restoreAcrossTextRuns(source: Paragraph, target: Paragraph, point: TextPoint, index: number): TextPoint | null {
  // Formatting can repartition runs without moving the selected text.
  // Keep the original side of a boundary when the new runs still share it.
  const offset = source.runs.slice(0,index).reduce((offset,run)=>offset+run.text.length,
    Math.min(point.offset,source.runs[index]!.text.length));
  const preferStart = point.offset===0 && index>0;
  return pointInRuns(target, offset, preferStart);
}

function pointInRuns(target: Paragraph, remaining: number, preferStart: boolean): TextPoint | null {
  for (const [i,run] of target.runs.entries()) {
    if (remaining<run.text.length || remaining===run.text.length && (!preferStart || i===target.runs.length-1)) {
      return {runId:run.id,offset:remaining};
    }
    remaining-=run.text.length;
  }
  return null;
}

type BodyBlock = Snapshot['blocks'][number];
const bodyParagraph = (block?: BodyBlock) => block?.type === 'paragraph' ? block.paragraph : undefined;

function sameParagraphPosition(a: Paragraph, b?: Paragraph): boolean {
  return b !== undefined && a.anchor === b.anchor && a.runs.length === b.runs.length &&
    a.runs.every((run, i) => run.text === b.runs[i]?.text);
}

function sameBlockPosition(a: BodyBlock, b?: BodyBlock): boolean {
  if (a.type === 'paragraph') return sameParagraphPosition(a.paragraph, bodyParagraph(b));
  if (b?.type !== 'table' || b.rows.length !== a.rows.length) return false;
  return a.rows.every((row, r) => {
    const cells = b.rows[r]!.cells;
    return row.cells.length === cells.length && row.cells.every((cell, c) => {
      const targets = cells[c]!.paragraphs;
      return targets.length === cell.paragraphs.length && cell.paragraphs.every((p, i) => sameParagraphPosition(p, targets[i]));
    });
  });
}

// This mapping is for committed Undo/Redo. A single new native right anchor,
// unchanged surrounding blocks and exactly preserved text identify the join.
// Identical words elsewhere in the document are never used as landmarks.
export function restoreSplitHistorySelection(previous: Snapshot, next: Snapshot, selection: TextSelection): TextSelection | undefined {
  if (previous.id !== next.id || next.revision !== previous.revision + 1 ||
    Math.abs(previous.blocks.length - next.blocks.length) !== 1) return;
  const wasSplit = previous.blocks.length > next.blocks.length;
  const longer = wasSplit ? previous : next;
  const shorter = wasSplit ? next : previous;
  const longerIndex = indexParagraphs(longer);
  const shorterIndex = indexParagraphs(shorter);
  const added = [...longerIndex.byAnchor].filter(([id]) => !shorterIndex.byAnchor.has(id));
  if (added.length !== 1) return;
  const extra = added[0]![1];
  if (!extra) return;
  const at = longer.blocks.findIndex(block => bodyParagraph(block) === extra.paragraph);
  if (at < 1) return;
  const left = bodyParagraph(longer.blocks[at - 1]);
  const right = extra.paragraph;
  const joined = bodyParagraph(shorter.blocks[at - 1]);
  if (!left || !joined || left.anchor !== joined.anchor || left.sectionId !== right.sectionId ||
    left.anchor && (!longerIndex.byAnchor.get(left.anchor) || !shorterIndex.byAnchor.get(left.anchor)) ||
    [left, right, joined].some(p => !p.structureEditable || p.pageBreakBefore || p.pageBreakAfter || p.columnBreakAfter ||
      !p.runs.length || p.runs.some(run => !run.editable))) return;
  const leftText = paragraphText(left), rightText = paragraphText(right);
  if (!leftText && !rightText || paragraphText(joined) !== leftText + rightText) return;
  if (!shorter.blocks.every((block, index) => index === at - 1 || sameBlockPosition(block, longer.blocks[index < at ? index : index + 1]))) return;

  const source = wasSplit ? [left, right] : [joined];
  let usedJoin = false;
  const locate = (point: TextPoint) => {
    const paragraph = source.find(p => p.runs.some(run => run.id === point.runId));
    if (!paragraph) return restoreAnchoredPoint(previous, next, point, true);
    const index = paragraph.runs.findIndex(run => run.id === point.runId);
    if (!isTextBoundary(paragraph.runs[index]!.text, point.offset)) return;
    usedJoin = true;
    const offset = paragraph.runs.slice(0, index).reduce((total, run) => total + run.text.length, point.offset);
    const into = wasSplit ? joined : offset < leftText.length ? left : right;
    const position = wasSplit ? offset + (paragraph === right ? leftText.length : 0) : offset - (into === right ? leftText.length : 0);
    const mapped = pointInRuns(into, position, point.offset === 0 && (index > 0 || paragraph === right));
    if (!mapped) return;
    const run = into.runs.find(run => run.id === mapped.runId);
    return run && isTextBoundary(run.text, mapped.offset) ? mapped : undefined;
  };
  const anchor = locate(selection.anchor), focus = locate(selection.focus);
  return usedJoin && anchor && focus ? {anchor, focus} : undefined;
}

function paragraphText(paragraph: Paragraph): string {
  return paragraph.runs.map(run => run.text).join('');
}

// Text used to confirm a later location stays in the document preview only.
const maximumRelocatableText = 8192;
const excerpt = (value: string) => value.length > 280 ? value.slice(0, 280) + '…' : value;

export type ParagraphChange = {
  key: string;
  label: string;
  anchor?: string;
  before: string;
  after: string;
  resultText?: string;
};

export type DocumentChangePreview = ParagraphChange & { session: string; revision: number };
export type VisibleDocumentChange = Pick<ParagraphChange, 'key' | 'before' | 'after'> & { id: string; location: string; revision: number };

export function indexParagraphs(snapshot: Snapshot | undefined) {
  type Entry = ReturnType<typeof paragraphs>[number];
  const byKey = new Map<string, Entry>();
  const byAnchor = new Map<string, Entry | undefined>();
  for (const entry of snapshot ? paragraphs(snapshot) : []) {
    byKey.set(entry.key, entry);
    const anchor = entry.paragraph.anchor;
    if (anchor) byAnchor.set(anchor, byAnchor.has(anchor) ? undefined : entry);
  }
  return { byKey, byAnchor };
}

export function resolveParagraphChange(snapshot: Snapshot, preview: DocumentChangePreview,
  index = indexParagraphs(snapshot)): { key: string; label: string } | undefined {
  if (preview.session !== snapshot.id || preview.revision > snapshot.revision) return;
  if (preview.revision === snapshot.revision) {
    const entry = index.byKey.get(preview.key);
    if (entry && entry.paragraph.anchor === preview.anchor) return entry;
    return;
  }
  if (!preview.anchor || preview.resultText === undefined) return;
  const entry = index.byAnchor.get(preview.anchor);
  if (entry && paragraphText(entry.paragraph) === preview.resultText) return entry;
}

export function compareParagraphs(previous: Snapshot, next: Snapshot, textOnly = false): ParagraphChange[] {
  if (previous.id !== next.id || next.revision !== previous.revision + 1) return [];
  const before = paragraphs(previous), after = paragraphs(next);
  const beforeByAnchor = new Map(before.flatMap(entry => entry.paragraph.anchor ? [[entry.paragraph.anchor, entry] as const] : []));
  const sameTopology = textOnly && before.length === after.length &&
    before.every((entry, index) => entry.key === after[index]!.key);
  return after.flatMap((entry, index) => {
    const anchor = entry.paragraph.anchor;
    const old = anchor ? beforeByAnchor.get(anchor) : sameTopology ? before[index] : undefined;
    if (!old) return [];
    const oldText = paragraphText(old.paragraph);
    const newText = paragraphText(entry.paragraph);
    if (oldText === newText) return [];
    return [{ key: entry.key, anchor, label: entry.label, before: excerpt(oldText), after: excerpt(newText),
      resultText: anchor && newText.length <= maximumRelocatableText ? newText : undefined }];
  });
}
