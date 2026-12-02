import type { Paragraph, Snapshot, TabStop } from './contracts';
import { isTextBoundary, type TextPoint, type TextSelection } from './selection';

export function mergeTabStops(previous: TabStop[] | undefined, changes: TabStop[]): TabStop[] {
  const stops = new Map(previous?.map(stop => [stop.position, stop]));
  for (const stop of changes) stops.set(stop.position, stop);
  return [...stops.values()].sort((a,b) => a.position - b.position);
}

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

function paragraphCount(snapshot: Snapshot): number {
  let count = 0;
  for (const block of snapshot.blocks) {
    if (block.type === 'paragraph') count++;
    else for (const row of block.rows) for (const cell of row.cells) count += cell.paragraphs.length;
  }
  return count;
}

type ParagraphSplit = {
  joined: Paragraph;
  parts: Array<{ paragraph: Paragraph; start: number; end: number }>;
};

// Infer committed split/join boundaries from native anchors in document order.
// Every fragment and all intervening blocks must account for the entire change,
// including consecutive paragraphs inside the same unchanged table cell.
function matchParagraphSplits(previous: Snapshot, next: Snapshot) {
  if (previous.id !== next.id || next.revision !== previous.revision + 1) return;
  const paragraphDelta = paragraphCount(previous) - paragraphCount(next);
  if (!paragraphDelta) return;
  const previousWasSplit = paragraphDelta > 0;
  const longer = previousWasSplit ? previous : next;
  const shorter = previousWasSplit ? next : previous;
  const longerIndex = indexParagraphs(longer);
  const shorterIndex = indexParagraphs(shorter);
  const added = new Set<string>();
  for (const [id, entry] of longerIndex.byAnchor) {
    if (shorterIndex.byAnchor.has(id)) continue;
    if (!entry) return;
    added.add(id);
  }
  if (added.size !== Math.abs(paragraphDelta)) return;

  const groups: ParagraphSplit[] = [];
  const editable = (p: Paragraph) => p.structureEditable && !p.pageBreakBefore && !p.pageBreakAfter && !p.columnBreakAfter &&
    p.runs.length > 0 && p.runs.every(run => run.editable);
  const paragraphBlocks = (paragraphs: Paragraph[]): BodyBlock[] => paragraphs.map(paragraph =>
    ({type:'paragraph', id:paragraph.id, paragraph}));
  const matchBlocks = (shorterBlocks: BodyBlock[], longerBlocks: BodyBlock[]): boolean => {
    let cursor = 0;
    for (const block of shorterBlocks) {
      const candidate = longerBlocks[cursor++];
      if (block.type === 'table') {
        if (candidate?.type !== 'table' || candidate.rows.length !== block.rows.length) return false;
        for (const [r, row] of block.rows.entries()) {
          const nextRow = candidate.rows[r]!;
          if (row.height !== nextRow.height || row.cells.length !== nextRow.cells.length) return false;
          for (const [c, cell] of row.cells.entries()) {
            const target = nextRow.cells[c]!;
            if (!matchBlocks(paragraphBlocks(cell.paragraphs), paragraphBlocks(target.paragraphs))) return false;
          }
        }
        continue;
      }
      const left = bodyParagraph(candidate), following = bodyParagraph(longerBlocks[cursor]);
      const joined = block.paragraph;
      if (!following?.anchor || !added.has(following.anchor)) {
        if (!sameParagraphPosition(joined, left)) return false;
        continue;
      }
      if (!left || left.anchor !== joined.anchor ||
        left.anchor && (!longerIndex.byAnchor.get(left.anchor) || !shorterIndex.byAnchor.get(left.anchor)) ||
        !editable(left) || !editable(joined)) return false;

      const fragments = [left];
      while (cursor < longerBlocks.length) {
        const part = bodyParagraph(longerBlocks[cursor]);
        if (!part?.anchor || !added.has(part.anchor)) break;
        if (part.sectionId !== left.sectionId || !editable(part)) return false;
        fragments.push(part);
        cursor++;
      }
      const texts = fragments.map(paragraphText);
      const joinedText = paragraphText(joined);
      if (!joinedText || joinedText !== texts.join('')) return false;
      let start = 0;
      groups.push({ joined, parts: fragments.map((paragraph, index) => {
        const end = start + texts[index]!.length;
        const part = { paragraph, start, end };
        start = end;
        return part;
      }) });
    }
    return cursor === longerBlocks.length;
  };
  if (matchBlocks(shorter.blocks, longer.blocks)) return { previousWasSplit, groups };
}

export function restoreSplitSelection(previous: Snapshot, next: Snapshot, selection: TextSelection): TextSelection | undefined {
  const split = matchParagraphSplits(previous, next);
  if (!split) return;
  const { previousWasSplit, groups } = split;
  let usedJoin = false;
  const locate = (point: TextPoint) => {
    for (const { joined, parts } of groups) {
      const fragment = previousWasSplit ? parts.find(({ paragraph }) => paragraph.runs.some(run => run.id === point.runId)) : undefined;
      const paragraph = previousWasSplit ? fragment?.paragraph : joined;
      const index = paragraph?.runs.findIndex(run => run.id === point.runId) ?? -1;
      if (!paragraph || index < 0) continue;
      if (!isTextBoundary(paragraph.runs[index]!.text, point.offset)) return;
      const offset = paragraph.runs.slice(0, index).reduce((total, run) => total + run.text.length, point.offset);
      const destination = previousWasSplit ? undefined : parts.find(part => offset < part.end) ?? parts.at(-1)!;
      const into = destination?.paragraph ?? joined;
      const position = offset + (fragment?.start ?? 0) - (destination?.start ?? 0);
      const preferStart = point.offset === 0 && (index > 0 || fragment !== undefined && fragment !== parts[0]);
      const mapped = pointInRuns(into, position, preferStart);
      const run = mapped && into.runs.find(run => run.id === mapped.runId);
      if (!run || !isTextBoundary(run.text, mapped.offset)) return;
      usedJoin = true;
      return mapped;
    }
    return restoreAnchoredPoint(previous, next, point, true);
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
  structure?: 'split' | 'merge';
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
  const byId = new Map<string, Entry>();
  const byAnchor = new Map<string, Entry | undefined>();
  for (const entry of snapshot ? paragraphs(snapshot) : []) {
    byKey.set(entry.key, entry);
    byId.set(entry.paragraph.id, entry);
    const anchor = entry.paragraph.anchor;
    if (anchor) byAnchor.set(anchor, byAnchor.has(anchor) ? undefined : entry);
  }
  return { byKey, byId, byAnchor };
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


export function compareParagraphStructure(previous: Snapshot, next: Snapshot): ParagraphChange[] {
  const split = matchParagraphSplits(previous, next);
  if (!split) return [];
  const locations = new Map(paragraphs(next).map(entry => [entry.paragraph.id, entry]));
  const changes: ParagraphChange[] = [];
  for (const { joined, parts } of split.groups) {
    const previousText = split.previousWasSplit ? parts.map(({ paragraph }) => paragraphText(paragraph)).join('\n') : paragraphText(joined);
    const destinations = split.previousWasSplit ? [joined] : parts.map(({ paragraph }) => paragraph);
    for (const destination of destinations) {
      const location = locations.get(destination.id);
      if (!location) continue;
      const text = paragraphText(destination);
      changes.push({
        structure: split.previousWasSplit ? 'merge' : 'split',
        key: location.key, anchor: destination.anchor, label: location.label,
        before: excerpt(previousText), after: excerpt(text),
        resultText: destination.anchor && text.length <= maximumRelocatableText ? text : undefined,
      });
    }
  }
  return changes;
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
