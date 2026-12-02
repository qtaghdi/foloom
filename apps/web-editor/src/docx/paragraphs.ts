import type { Paragraph, Snapshot } from './contracts';
import type { TextPoint } from './selection';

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
  let remaining = source.runs.slice(0,index).reduce((offset,run)=>offset+run.text.length,
    Math.min(point.offset,source.runs[index]!.text.length));
  const preferStart = point.offset===0 && index>0;
  for (const [i,run] of target.runs.entries()) {
    if (remaining<run.text.length || remaining===run.text.length && (!preferStart || i===target.runs.length-1)) {
      return {runId:run.id,offset:remaining};
    }
    remaining-=run.text.length;
  }
  return null;
}

export function compareParagraphs(previous: Snapshot, next: Snapshot, textOnly = false) {
  if (previous.id !== next.id || next.revision !== previous.revision + 1) return [];
  const before = paragraphs(previous), after = paragraphs(next);
  const beforeByAnchor = new Map(before.flatMap(entry => entry.paragraph.anchor ? [[entry.paragraph.anchor,entry] as const]:[]));
  const sameTopology = textOnly && before.length === after.length &&
    before.every((entry,index)=>entry.key===after[index]!.key);
  const preview = (value:string) => value.length>280 ? `${value.slice(0,280)}…`:value;
  return after.flatMap((entry,index)=>{
    const anchor=entry.paragraph.anchor;
    const old=anchor ? beforeByAnchor.get(anchor) : sameTopology ? before[index] : undefined;
    if(!old)return [];
    const oldText=old.paragraph.runs.map(run=>run.text).join('');
    const newText=entry.paragraph.runs.map(run=>run.text).join('');
    if(oldText===newText)return [];
    return [{key:entry.key,anchor,label:entry.label,before:preview(oldText),after:preview(newText)}];
  });
}
