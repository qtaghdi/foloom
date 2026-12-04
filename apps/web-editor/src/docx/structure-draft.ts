import { splitRunFonts } from './run-fonts';
import { previewLists } from './lists';
import { mergeTabStops } from './paragraphs';
import type { Snapshot, Paragraph, Run, ParagraphOperation, DraftFocus, StructureAction, InlineStyle, ParagraphFormat, ListDefinition } from './contracts';
import type { ClipboardParagraph, ListClipboardTemplate } from './clipboard';
import { isTextBoundary, graphemeOffsets, type TextSelection, type TextPoint } from './selection';
import { validateRunText } from './validation';

type DraftRun = Run & { sourceId: string; useParagraphDefaults?: true; style?: InlineStyle };
type DraftParagraph = Omit<Paragraph, 'runs'> & { sourceId: string; newIdentity?: true; styleDefaults?: true; format?: ParagraphFormat; runs: DraftRun[] };
type Group = { body: boolean; originals: Paragraph[]; current: DraftParagraph[]; changed: boolean; next?: Paragraph };

// Local identities survive splits and moves until commit. Source identities are
// revision-scoped formatting references and are never submitted as new OOXML IDs.
export class StructureDraft {
  private serial = 0;
  private otherText = new Map<string, string>();
  private groups: Group[] = [];
  private paragraphGroup = new Map<string, Group>();
  private listClipboard?: { token: string; text: string; group: Group; paragraphs: DraftParagraph[] };
  constructor(private readonly original: Snapshot) {
    const collect = (paragraphs: Paragraph[], body = false) => {
      let group: Group | undefined;
      for (const paragraph of paragraphs) {
        if (group && (!paragraph.structureEditable || group.originals.length >= 500)) {
          group.next = paragraph;
          group = undefined;
        }
        if (!paragraph.structureEditable) continue;
        if (!group) { group = { body, originals: [], current: [], changed: false }; this.groups.push(group); }
        group.originals.push(paragraph);
        group.current.push({ ...paragraph, sourceId: paragraph.id, runs: paragraph.runs.map(run => ({ ...run, sourceId: run.id })) });
        this.paragraphGroup.set(paragraph.id, group);
      }
    };
    let body: Paragraph[] = [];
    for (const block of original.blocks) {
      if (block.type === 'paragraph') body.push(block.paragraph);
      else { collect(body, true); body = []; for (const row of block.rows) for (const cell of row.cells) collect(cell.paragraphs); }
    }
    collect(body, true);
  }
  currentText(runId: string): string | undefined { return this.find(runId)?.run.text ?? this.otherText.get(runId); }
  capture(): string {
    return JSON.stringify({ serial: this.serial, groups: this.groups.map(g => ({ current: g.current, changed: g.changed })), otherText: [...this.otherText] });
  }
  restore(captured: string): void {
    const state = JSON.parse(captured) as { serial: number; groups: Array<{ current: DraftParagraph[]; changed: boolean }>; otherText: Array<[string, string]> };
    this.serial = state.serial;
    state.groups.forEach((g, i) => { this.groups[i]!.current = g.current; this.groups[i]!.changed = g.changed; });
    this.otherText = new Map(state.otherText);
  }
  private id(): string { return `draft:${++this.serial}`; }
  private find(runId: string) {
    for (const group of this.groups) for (const [p, paragraph] of group.current.entries()) {
      const r = paragraph.runs.findIndex(run => run.id === runId);
      if (r >= 0) return { group, p, r, paragraph, run: paragraph.runs[r]! };
    }
  }
  // Text inputs stay mounted while typing and IME composition is in progress.
  edit(runId: string, text: string): boolean {
    const found = this.find(runId);
    if (!found) { this.otherText.set(runId, text); return false; }
    found.run.text = text;
    return found.group.changed;
  }
  hasChanges(): boolean { return this.groups.some(group => group.changed); }
  operations(): ParagraphOperation[] {
    return this.groups.filter(group => group.changed).map(group => ({
      type: 'replace_paragraphs', targetId: group.originals[0]!.id, endTargetId: group.originals.at(-1)!.id,
      expectedText: group.originals.map(p => p.runs.map(r => r.text).join('')).join('\n'), text: '',
      paragraphs: group.current.map(p => ({ sourceId: p.sourceId, newIdentity: p.newIdentity, styleDefaults: p.styleDefaults, ...(p.format ? {format:p.format}:{}), runs: p.runs.map(r => ({ sourceId: r.sourceId, text: r.text, ...(r.useParagraphDefaults ? { useParagraphDefaults: r.useParagraphDefaults } : {}), ...(r.style ? { style: r.style } : {}) })) })),
    }));
  }
  ownsOriginal(runId: string): boolean {
    return this.groups.some(group => group.changed && group.originals.some(p => p.runs.some(r => r.id === runId)));
  }
  canMoveBodyParagraph(direction: -1 | 1, selection: TextSelection): boolean {
    return Boolean(this.bodyParagraphMove(direction, selection));
  }
  private bodyParagraphMove(direction: -1 | 1, selection: TextSelection) {
    const anchor = this.find(selection.anchor.runId), focus = this.find(selection.focus.runId);
    if (!anchor?.group.body || focus?.group !== anchor.group ||
      !isTextBoundary(anchor.run.text, selection.anchor.offset) || !isTextBoundary(focus.run.text, selection.focus.offset)) return;

    const { group } = anchor;
    const [first, last, endOffset] = anchor.p <= focus.p
      ? [anchor, focus, selection.focus.offset] : [focus, anchor, selection.anchor.offset];
    const start = first.p;
    let end = last.p - Number(first.p !== last.p && last.r === 0 && endOffset === 0);
    const list = first.paragraph.list;
    const inList = Boolean(list?.id || list?.key);
    const level = (p: Paragraph) => p.list?.level ?? 0;
    const firstLevel = level(first.paragraph);
    const sameList = (p: Paragraph) => inList
      ? p.list?.id === list?.id && p.list?.key === list?.key : !p.list?.id && !p.list?.key;
    const compatible = (p: DraftParagraph | undefined): p is DraftParagraph => Boolean(p &&
      p.sectionId === first.paragraph.sectionId && !p.pageBreakBefore && !p.pageBreakAfter && !p.columnBreakAfter && sameList(p));
    const isChild = (p?: Paragraph) => p && p.sectionId === first.paragraph.sectionId && inList && sameList(p) && level(p) > firstLevel;
    const descendants = (index: number, step: -1 | 1) => {
      while (inList && index >= 0 && index < group.current.length) {
        const p = group.current[index];
        if (!compatible(p) || level(p) <= firstLevel) break;
        index += step;
      }
      return index;
    };
    for (const p of group.current.slice(start, end + 1)) {
      if (!compatible(p) || level(p) < firstLevel) return;
    }
    // Children stay attached to the selected list items and to the sibling
    // they pass. A nested item cannot move above its own parent.
    end = descendants(end + 1, 1) - 1;
    if (isChild(group.current[end + 1] ?? group.next)) return;
    const sibling = direction === -1 ? descendants(start - 1, -1) : end + 1;
    const neighbor = group.current[sibling];
    if (!compatible(neighbor) || level(neighbor) !== firstLevel) return;
    const neighborEnd = direction === -1 ? start - 1 : descendants(sibling + 1, 1) - 1;
    if (direction === 1 && isChild(group.current[neighborEnd + 1] ?? group.next)) return;
    return { group, start, end, sibling, neighborEnd };
  }
  moveBodyParagraph(direction: -1 | 1, selection: TextSelection): DraftFocus | undefined {
    const move = this.bodyParagraphMove(direction, selection);
    if (!move || this.groups.some(g => g.current.some(p => p.runs.some(r => validateRunText(r.text))))) return;
    const { group, start, end, sibling, neighborEnd } = move;
    const selected = group.current.slice(start, end + 1);
    const neighbor = group.current.slice(sibling, neighborEnd + 1);
    const reordered = direction === -1 ? [...selected, ...neighbor] : [...neighbor, ...selected];
    group.current.splice(Math.min(start, sibling), reordered.length, ...reordered);
    group.changed = true;
    const { runId, offset } = selection.focus;
    return { runId, start: offset, end: offset, selection };
  }
  change(action: StructureAction, runId: string, start: number, end: number, insertion?: string): DraftFocus | undefined {
    if (action === 'moveUp' || action === 'moveDown') {
      return this.moveBodyParagraph(action === 'moveUp' ? -1 : 1, { anchor: { runId, offset: start }, focus: { runId, offset: end } });
    }
    const found = this.find(runId);
    if (!found || this.groups.some(g => g.current.some(p => p.runs.some(r => validateRunText(r.text))))) return;
    const { group, p, r, paragraph, run } = found;
    if (start < 0 || end < start || end > run.text.length || validateRunText(run.text.slice(0, start)) || validateRunText(run.text.slice(end))) return;
    let focus: DraftFocus;
    if (action === 'split') {
      if (insertion && insertion.length > 1024 * 1024) return;
      const pieces = (insertion ?? '\n').replace(/\r\n?/g, '\n').split('\n');
      if (pieces.length < 2 || pieces.length + group.current.length - 1 > 1000 || pieces.some(text => validateRunText(text))) return;
      const left: DraftParagraph = { ...paragraph, runs: [...paragraph.runs.slice(0, r), { ...run, text: run.text.slice(0, start) + pieces[0] }] };
      const next: DraftParagraph[] = pieces.slice(1).map(text => ({ ...paragraph, id: this.id(), runs: [{ ...run, id: this.id(), text }] }));
      const last = next.at(-1)!;
      focus = { runId: last.runs[0]!.id, start: last.runs[0]!.text.length, end: last.runs[0]!.text.length };
      last.runs[0]!.text += run.text.slice(end);
      last.runs.push(...paragraph.runs.slice(r + 1));
      group.current.splice(p, 1, left, ...next);
    } else {
      if (start !== end) return;
      const backward = action === 'mergeBackward';
      if (backward ? r !== 0 || start !== 0 || p === 0 : r !== paragraph.runs.length - 1 || start !== run.text.length || p === group.current.length - 1) return;
      const first = group.current[backward ? p - 1 : p]!;
      const second = group.current[backward ? p : p + 1]!;
      const boundary = first.runs.at(-1)!;
      focus = { runId: boundary.id, start: boundary.text.length, end: boundary.text.length };
      group.current.splice(backward ? p - 1 : p, 2, { ...first, runs: [...first.runs, ...second.runs] });
    }
    group.changed = true;
    return focus;
  }
  private orderedRuns() {
    const snapshot = this.snapshot();
    return snapshot.blocks.flatMap(block => (block.type === 'paragraph' ? [block.paragraph] : block.rows.flatMap(r => r.cells.flatMap(c => c.paragraphs)))
      .flatMap(paragraph => paragraph.runs.map(run => ({ paragraph, run }))));
  }
  normalized(selection: TextSelection) {
    const runs = this.orderedRuns();
    const a = runs.findIndex(x => x.run.id === selection.anchor.runId), b = runs.findIndex(x => x.run.id === selection.focus.runId);
    if (a < 0 || b < 0) return;
    const backward = a > b || a === b && selection.anchor.offset > selection.focus.offset;
    const start = backward ? selection.focus : selection.anchor, end = backward ? selection.anchor : selection.focus;
    const first = backward ? b : a, last = backward ? a : b;
    if (!isTextBoundary(runs[first]!.run.text, start.offset) || !isTextBoundary(runs[last]!.run.text, end.offset)) return;
    return { start, end, runs: runs.slice(first, last + 1) };
  }
  selectedText(selection: TextSelection): string | undefined {
    const range = this.normalized(selection); if (!range) return;
    let previous: string | undefined;
    return range.runs.map(({ paragraph, run }, index) => {
      const separator = previous && previous !== paragraph.id ? '\n' : '';
      previous = paragraph.id;
      return separator + run.text.slice(index === 0 ? range.start.offset : 0, index === range.runs.length - 1 ? range.end.offset : undefined);
    }).join('');
  }
  deletion(selection: TextSelection, direction: 'backward' | 'forward', unit: 'grapheme' | 'word' = 'grapheme'): TextSelection | undefined {
    const normalized = this.normalized(selection); if (!normalized) return;
    if (normalized.start.runId !== normalized.end.runId || normalized.start.offset !== normalized.end.offset) return selection;
    const runs = this.orderedRuns(); const index = runs.findIndex(x => x.run.id === selection.anchor.runId);
    const { run, paragraph } = runs[index]!;
    const offset = selection.anchor.offset;
    const boundaries = graphemeOffsets(run.text);
    let target: TextPoint | undefined;
    if (direction === 'backward' && offset > 0 || direction === 'forward' && offset < run.text.length) {
      let next = direction === 'backward' ? boundaries.filter(n => n < offset).at(-1)! : boundaries.find(n => n > offset)!;
      if (unit === 'word' && typeof Intl.Segmenter === 'function') {
        const words = [...new Intl.Segmenter(undefined, { granularity: 'word' }).segment(run.text)];
        if (direction === 'backward') {
          const candidates = words.filter(word => word.index < offset);
          while (candidates.length > 1 && !candidates.at(-1)!.segment.trim()) candidates.pop();
          next = candidates.at(-1)?.index ?? 0;
        } else {
          const candidates = words.filter(word => word.index + word.segment.length > offset);
          while (candidates.length > 1 && !candidates[0]!.segment.trim()) candidates.shift();
          const word = candidates[0]; next = word ? word.index + word.segment.length : run.text.length;
        }
      }
      target = { runId: run.id, offset: next };
    } else {
      const neighbor = runs[index + (direction === 'backward' ? -1 : 1)];
      if (!neighbor || !neighbor.run.editable) return;
      const current = this.find(run.id), adjacent = this.find(neighbor.run.id);
      if (!current || !adjacent || current.group !== adjacent.group) return;
      if (neighbor.paragraph.id !== paragraph.id) target = { runId: neighbor.run.id, offset: direction === 'backward' ? neighbor.run.text.length : 0 };
      else {
        const offsets = graphemeOffsets(neighbor.run.text);
        target = { runId: neighbor.run.id, offset: direction === 'backward' ? offsets.at(-2) ?? 0 : offsets[1] ?? 0 };
      }
    }
    return { anchor: selection.anchor, focus: target };
  }
  replace(selection: TextSelection, text: string, inline = false, rich?: ClipboardParagraph[], paragraphBreak = false): DraftFocus | undefined {
    if (text.length > 1024 * 1024 || text.split('\n').some(value => validateRunText(value))) return;
    const range = this.normalized(selection);
    if (!range || range.runs.some(x => !x.run.editable)) return;
    const first = this.find(range.start.runId), last = this.find(range.end.runId);
    if (!first || !last) return;
    // Cells and discontinuous body groups remain separate structural containers.
    // One selection may clear several containers, but never merge their topology.
    const spans = new Map<Group, { first: ReturnType<StructureDraft['find']> & {}; last: ReturnType<StructureDraft['find']> & {}; start: number; end: number }>();
    for (const [index, item] of range.runs.entries()) {
      const found = this.find(item.run.id); if (!found) return;
      const existing = spans.get(found.group);
      if (existing) { existing.last = found; existing.end = index === range.runs.length - 1 ? range.end.offset : found.run.text.length; }
      else spans.set(found.group, { first: found, last: found, start: index === 0 ? range.start.offset : 0, end: index === range.runs.length - 1 ? range.end.offset : found.run.text.length });
    }
    const prepared: Array<{ group: Group; from: number; count: number; paragraphs: DraftParagraph[] }> = [];
    let focus: DraftFocus | undefined;
    for (const [group, span] of spans) {
      const insertion = group === first.group ? text : '';
      const pieces = inline ? [insertion] : insertion.split('\n');
      const { first: a, last: b } = span;
      if (group.current.length - (b.p - a.p + 1) + (rich && group === first.group ? rich.length : pieces.length) > 1000) return;
      if (rich && group === first.group) {
        const prefix = { ...a.run, text: a.run.text.slice(0, span.start) };
        const result: DraftParagraph[] = rich.map((paragraph,index) => ({ ...a.paragraph, id:index===0?a.paragraph.id:this.id(), runs:paragraph.map(run => ({
          ...a.run, id:this.id(), text:run.text,
          style:{...a.run.style,...run.style}, ...run.style,
        })) }));
        if (prefix.text) result[0]!.runs.unshift(...a.paragraph.runs.slice(0,a.r),prefix);
        else result[0]!.runs.unshift(...a.paragraph.runs.slice(0,a.r));
        const final=result.at(-1)!;const inserted=final.runs.at(-1)!;
        focus={runId:inserted.id,start:inserted.text.length,end:inserted.text.length};
        const suffix={...b.run,id:result.some(p=>p.runs.some(r=>r.id===b.run.id))?this.id():b.run.id,text:b.run.text.slice(span.end)};
        if (suffix.text) final.runs.push(suffix);
        final.runs.push(...b.paragraph.runs.slice(b.r+1));
        prepared.push({group,from:a.p,count:b.p-a.p+1,paragraphs:result});
        continue;
      }
      if (paragraphBreak && !inline && insertion === '\n' && range.start.runId === range.end.runId &&
          range.start.offset === range.end.offset && span.start === 0 && a.paragraph.runs.slice(0, a.r).every(run => !run.text) && a.paragraph.runs.some(run => run.text)) {
        // An empty paragraph inserted before existing text gets a new Word ID.
        // Keep the original paragraph and its selection targets with its content.
        const blank: DraftParagraph = {...a.paragraph, id: this.id(), anchor: undefined, newIdentity: true,
          runs: [{...a.run, id: this.id(), text: ''}]};
        prepared.push({group, from: a.p, count: 1, paragraphs: [blank, a.paragraph]});
        focus = {runId: a.run.id, start: 0, end: 0};
        continue;
      }
      const left = { ...a.run, text: a.run.text.slice(0, span.start) + pieces[0] };
      const result: DraftParagraph[] = [{ ...a.paragraph, runs: [...a.paragraph.runs.slice(0, a.r), left] }];
      const following = paragraphBreak && !inline && text === '\n' && a.run === b.run && span.start === span.end &&
        span.end === a.run.text.length && a.r === a.paragraph.runs.length - 1 ? this.followingParagraph(a.paragraph, a.run, group) : undefined;
      if (following) result.push(following);
      else for (const piece of pieces.slice(1)) result.push({ ...a.paragraph, id: this.id(), runs: [{ ...a.run, id: this.id(), text: piece }] });
      const final = result.at(-1)!, inserted = final.runs.at(-1)!;
      if (group === first.group) focus = { runId: inserted.id, start: inserted.text.length, end: inserted.text.length };
      const suffix = { ...b.run, id: a.run.id === b.run.id ? this.id() : b.run.id, text: b.run.text.slice(span.end) };
      // Retain a suffix run only when it carries content. A zero-width typing
      // position already uses the insertion run's original formatting source.
      if (suffix.text) final.runs.push(suffix);
      final.runs.push(...b.paragraph.runs.slice(b.r + 1));
      prepared.push({ group, from: a.p, count: b.p - a.p + 1, paragraphs: result });
    }
    for (const item of prepared) { item.group.current.splice(item.from, item.count, ...item.paragraphs); item.group.changed = true; }
    return focus;
  }
  private followingParagraph(paragraph: DraftParagraph, run: DraftRun, group: Group): DraftParagraph | undefined {
    if (!group.body || paragraph.list?.id || paragraph.list?.key || paragraph.pageBreakBefore || paragraph.pageBreakAfter || paragraph.columnBreakAfter ||
      run.style) return;
    const style = this.original.styles?.find(style => style.id === paragraph.styleId)?.following;
    if (!style) return;
    return {
      sourceId: paragraph.sourceId, id: this.id(), sectionId: paragraph.sectionId, styleId: style.id,
      structureEditable: true, newIdentity: true, styleDefaults: true, format: {styleId: style.id},
      layout: style.layout, outlineLevel: style.outlineLevel,
      runs: [{...style.run, sourceId: run.sourceId, id: this.id(), paragraphStyleOnly: true, useParagraphDefaults: true, baseStyle: style.run}],
    };
  }
  formatParagraph(selection: TextSelection, format: ParagraphFormat): DraftFocus | undefined {
    const range=this.normalized(selection);if(!range)return;
    const found=range.runs.map(item=>this.find(item.run.id));if(found.some(item=>!item))return;
    const selected=new Set<DraftParagraph>();
    found.forEach((item,index)=>{if(index===found.length-1 && index>0 && range.end.offset===0 && !selected.has(item!.paragraph))return;selected.add(item!.paragraph);});
    for(const p of selected){
      const merged={...p.format,...format};
      if(format.firstLine!==undefined)delete merged.hanging;
      if(format.hanging!==undefined)delete merged.firstLine;
      if(format.tabs) merged.tabs=mergeTabStops(p.format?.tabs,format.tabs);
      const previousTabs=p.layout?.tabs??[];
      p.format=merged;if(format.list!==undefined)p.list=format.list;if(format.styleId!==undefined)p.styleId=format.styleId;p.layout={...p.layout,...format};
      if (format.list !== undefined) p.inheritedListIndent = undefined;
      if (format.left !== undefined || format.firstLine !== undefined || format.hanging !== undefined) {
        const applyIndent = (previous: Paragraph['directListIndent']) => {
          const indent = {...previous};
          if (format.left !== undefined) indent.left = format.left;
          if (format.firstLine !== undefined) { indent.firstLine = format.firstLine; delete indent.hanging; }
          if (format.hanging !== undefined) { indent.hanging = format.hanging; delete indent.firstLine; }
          return indent;
        };
        p.directListIndent = applyIndent(p.directListIndent);
        if (p.inheritedListIndent) p.inheritedListIndent = applyIndent(p.inheritedListIndent);
      }
      if(format.tabs) {
        const current=new Map((previousTabs).map(tab=>[tab.position,tab]));
        for(const tab of merged.tabs??[]){if(tab.align==='clear')current.delete(tab.position);else current.set(tab.position,tab);}
        p.layout.tabs=[...current.values()].sort((a,b)=>a.position-b.position);
      }
      if(format.firstLine!==undefined)delete p.layout.hanging;
      if(format.hanging!==undefined)delete p.layout.firstLine;
      this.paragraphGroup.get(p.sourceId)!.changed=true;
    }
    return {runId:selection.focus.runId,start:selection.focus.offset,end:selection.focus.offset,selection};
  }
  selectedParagraphs(selection:TextSelection):Paragraph[] {
    const range=this.normalized(selection);if(!range)return [];const paragraphs=new Map<string,Paragraph>();
    range.runs.forEach((item,index)=>{if(index===range.runs.length-1&&index>0&&range.end.offset===0&&!paragraphs.has(item.paragraph.id))return;paragraphs.set(item.paragraph.id,item.paragraph);});return [...paragraphs.values()];
  }
  format(selection: TextSelection, style: InlineStyle): DraftFocus | undefined {
    const range=this.normalized(selection);if (!range) return;
    const found=range.runs.map(item=>this.find(item.run.id));
    if (found.some(item=>!item)) return;
    const collapsed=range.start.runId===range.end.runId && range.start.offset===range.end.offset;
    let first:TextPoint|undefined,last:TextPoint|undefined;
    for (const [index,item] of found.entries()) {
      const {run,paragraph,group}=item!;
      const start=index===0?range.start.offset:0,end=index===found.length-1?range.end.offset:run.text.length;
      if (!collapsed && start===end) continue;
      // An empty style ID removes the reference and must survive a direct reset.
      const combined:InlineStyle=style.reset?{
        ...(run.style?.styleId !== undefined && {styleId: run.style.styleId}),
        ...(run.style?.proofingLanguage && {proofingLanguage:run.style.proofingLanguage}),
        ...(run.style?.eastAsiaProofingLanguage && {eastAsiaProofingLanguage:run.style.eastAsiaProofingLanguage}),
        ...style,
      }:{...run.style,...style};
      if (style.font) {
        if (style.latinFont === undefined) delete combined.latinFont;
        if (style.eastAsiaFont === undefined) delete combined.eastAsiaFont;
      }
      const baseline=combined.reset ? {bold:false,italic:false,underline:false,strike:false,color:undefined,font:undefined,eastAsiaFont:undefined,sizeHalfPoints:undefined,highlight:undefined,vertical:undefined,...run.baseStyle} : run;
      const selected:DraftRun={...run,...baseline,...combined,font:combined.latinFont??combined.font??baseline.font,...combined.font?{eastAsiaFont:combined.eastAsiaFont??combined.font}:{},...combined.styleId!==undefined?{characterStyleId:combined.styleId}:{},id:this.id(),text:run.text.slice(start,end),style:combined};
      const pieces:DraftRun[]=[];
      if(start) pieces.push({...run,text:run.text.slice(0,start)});
      pieces.push(selected);
      if(end<run.text.length)pieces.push({...run,id:this.id(),text:run.text.slice(end)});
      const position=paragraph.runs.findIndex(r=>r.id===run.id);
      paragraph.runs.splice(position,1,...pieces);group.changed=true;
      first??={runId:selected.id,offset:0};last={runId:selected.id,offset:selected.text.length};
    }
    if(!first || !last)return;
    const forward=selection.anchor.runId===range.start.runId && selection.anchor.offset===range.start.offset;
    const selected={anchor:forward?first:last,focus:forward?last:first};
    return {runId:selected.focus.runId,start:selected.focus.offset,end:selected.focus.offset,selection:selected};
  }
  replaceRich(selection: TextSelection, paragraphs: ClipboardParagraph[]): DraftFocus | undefined {
    if (!paragraphs.length || paragraphs.length>1000 || paragraphs.some(p=>!p.length)) return;
    return this.replace(selection,paragraphs.map(p=>p.map(r=>r.text).join('')).join('\n'),false,paragraphs);
  }
  copyLocalList(selection: TextSelection, text: string): {token:string;template?:ListClipboardTemplate} | undefined {
    const range = this.normalized(selection);
    if (!range || !text || text.length > 1024 * 1024 || range.runs.some(({run}) => !run.editable)) return;
    const start = this.find(range.start.runId), end = this.find(range.end.runId);
    if (!start?.group.body || end?.group !== start.group || start.r !== 0 || range.start.offset !== 0) return;
    const {group} = start;
    const atNextStart = end.p > start.p && end.r === 0 && range.end.offset === 0;
    if (!atNextStart && (end.r !== end.paragraph.runs.length - 1 || range.end.offset !== end.run.text.length)) return;
    const paragraphs = group.current.slice(start.p, end.p + (atNextStart ? 0 : 1));
    const first = start.paragraph;
    const list = this.original.lists?.find(({id}) => id === first.list?.id);
    if (!list || first.list?.level || paragraphs.length > 100) return;
    for (const paragraph of paragraphs) {
      if (paragraph.sectionId !== first.sectionId || paragraph.pageBreakBefore || paragraph.pageBreakAfter || paragraph.columnBreakAfter ||
        paragraph.list?.id !== list.id || paragraph.list.key || !list.levels.some(({level}) => level === (paragraph.list?.level ?? 0)) ||
        paragraph.runs.some(run => validateRunText(run.text))) return;
    }
    const after = group.current[start.p + paragraphs.length] ?? group.next;
    if (after?.sectionId === first.sectionId && after?.list?.id === list.id && (after.list.level ?? 0) > 0) return;
    const token = globalThis.crypto?.randomUUID?.();
    if (!token) return;
    // The saved range plan and document-local identities stay here.
    this.listClipboard = {token, text, group, paragraphs: structuredClone(paragraphs)};
    if (!list.template || paragraphs.some(p => p.directListIndent || p.inheritedListIndent || p.layout?.tabs?.length ||
      p.layout?.bidi || p.layout?.textDirection && p.layout.textDirection !== 'lrTb' ||
      p.layout?.align && p.layout.align !== 'start' || !p.runs.some(run => run.text))) return {token};
    const uses = this.snapshot().blocks.flatMap(block => block.type === 'paragraph' ? [block.paragraph]
      : block.rows.flatMap(row => row.cells.flatMap(cell => cell.paragraphs))).filter(p => p.list?.id === list.id);
    if (uses.length !== paragraphs.length) return {token};
    return {token, template:{version:1, list:list.template, levels:paragraphs.map(p => p.list?.level ?? 0)}};
  }
  pasteLocalList(selection: TextSelection, token: string, text: string): DraftFocus | undefined {
    const copied = this.listClipboard;
    if (!copied || token !== copied.token || text.replace(/\r\n?/g, '\n') !== copied.text ||
      selection.anchor.runId !== selection.focus.runId || selection.anchor.offset !== 0 || selection.focus.offset !== 0) return;
    const target = this.find(selection.focus.runId);
    if (!target || target.group !== copied.group || target.r !== 0 || target.paragraph.list?.id || target.paragraph.list?.key ||
      target.paragraph.sectionId !== copied.paragraphs[0]!.sectionId || target.paragraph.pageBreakBefore || target.paragraph.pageBreakAfter ||
      target.paragraph.columnBreakAfter || target.group.current.length + copied.paragraphs.length > 1000) return;
    const paragraphs: DraftParagraph[] = copied.paragraphs.map(paragraph => ({
      ...paragraph, id: this.id(), anchor: undefined, newIdentity: true,
      runs: paragraph.runs.map(run => ({...run, id: this.id()})),
    }));
    const run = paragraphs.at(-1)!.runs.at(-1)!;
    target.group.current.splice(target.p, 0, ...paragraphs);
    target.group.changed = true;
    return {runId: run.id, start: run.text.length, end: run.text.length};
  }
  pasteListTemplate(selection: TextSelection, token: string, template: ListClipboardTemplate, content: ClipboardParagraph[], key: string): DraftFocus | undefined {
    if (token === this.listClipboard?.token || selection.anchor.runId !== selection.focus.runId ||
      selection.anchor.offset !== 0 || selection.focus.offset !== 0 || !content.length || content.length !== template.levels.length) return;
    const target = this.find(selection.focus.runId);
    if (!target?.group.body || target.r !== 0 || !target.run.paragraphStyleOnly || target.run.style ||
      target.paragraph.list?.id || target.paragraph.list?.key || target.paragraph.pageBreakBefore || target.paragraph.pageBreakAfter ||
      target.paragraph.columnBreakAfter || target.group.current.length + content.length > 1000 ||
      content.some(p => !p.length || p.some(run => validateRunText(run.text)))) return;
    const paragraphs: DraftParagraph[] = content.map((paragraph,index) => {
      const list = {key, level:template.levels[index]};
      return {
        id:this.id(), sourceId:target.paragraph.sourceId, structureEditable:true, sectionId:target.paragraph.sectionId,
        newIdentity:true, styleDefaults:true, list, format:{list,styleId:''},
        runs:paragraph.map(({text,style}) => ({
          ...style, id:this.id(), text, sourceId:target.run.sourceId, editable:true,
          bold:style?.bold??false, italic:style?.italic??false, style,
        })),
      };
    });
    const run = paragraphs.at(-1)!.runs.at(-1)!;
    target.group.current.splice(target.p, 0, ...paragraphs);
    target.group.changed = true;
    return {runId:run.id,start:run.text.length,end:run.text.length};
  }
  selectedRuns(selection:TextSelection):Run[] {
    const range=this.normalized(selection);if(!range)return [];
    const collapsed=range.start.runId===range.end.runId&&range.start.offset===range.end.offset;
    return range.runs.filter((item,index)=>collapsed||(index===range.runs.length-1?range.end.offset:item.run.text.length)>(index===0?range.start.offset:0)).map(item=>item.run);
  }
  selectedRich(selection: TextSelection): ClipboardParagraph[] | undefined {
    const range=this.normalized(selection);if (!range) return;
    const result:ClipboardParagraph[]=[];let previous:string|undefined;
    for (const [index,{paragraph,run}] of range.runs.entries()) {
      if (previous!==paragraph.id) result.push([]);previous=paragraph.id;
      const text = run.text.slice(index === 0 ? range.start.offset : 0, index === range.runs.length - 1 ? range.end.offset : undefined);
      const style: InlineStyle = {
        bold: run.bold, italic: run.italic, underline: Boolean(run.underline), strike: Boolean(run.strike),
        highlight: run.highlight ?? 'none', vertical: run.vertical ?? 'baseline', color: run.color, sizeHalfPoints: run.sizeHalfPoints,
      };
      for (const segment of splitRunFonts(run, text)) {
        result.at(-1)!.push({ text: segment.text, style: { ...style, font: segment.font } });
      }
    }
    return result;
  }
  snapshot(lists: ListDefinition[] = []): Snapshot {
    const expand = (paragraphs: Paragraph[]): Paragraph[] => {
      const emitted = new Set<Group>();
      return paragraphs.flatMap(p => {
        const group = this.paragraphGroup.get(p.id);
        if (!group) return [{ ...p, runs: p.runs.map(run => this.otherText.has(run.id) ? { ...run, text: this.otherText.get(run.id)! } : run) }];
        if (emitted.has(group)) return [];
        emitted.add(group);
        return group.current;
      });
    };
    let pending: Extract<Snapshot['blocks'][number], { type: 'paragraph' }>[] = [];
    const blocks: Snapshot['blocks'] = [];
    const flush = () => { blocks.push(...expand(pending.map(b => b.paragraph)).map(paragraph => ({ id: paragraph.id, type: 'paragraph' as const, paragraph }))); pending = []; };
    for (const block of this.original.blocks) {
      if (block.type === 'paragraph') pending.push(block);
      else { flush(); blocks.push({ ...block, rows: block.rows.map(row => ({ ...row, cells: row.cells.map(cell => ({ ...cell, paragraphs: expand(cell.paragraphs) })) })) }); }
    }
    flush();
    return previewLists({ ...this.original, blocks }, lists);
  }
}
