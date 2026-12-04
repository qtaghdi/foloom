import { exportDOCXCopy } from '../transport/save-docx-copy';
import { DraftRecovery, type RecoveryStatus } from './recovery';
import { previewSection,previewSections,validateSection } from './sections';
import { confirmSavedDocument, downloadSavedDocument, DocumentFileError, type DownloadedFile } from '../transport/document-files';
import { source } from '../i18n/index';
import { errorResponseSchema } from '../transport/schemas';
import { documentEvents } from '../transport/document-events';
import { scopedDocumentURL } from '../transport/document-scope';
import type { ClipboardParagraph, ListClipboardTemplate } from './clipboard';
import type { TextSelection } from './selection';
import { StructureDraft } from './structure-draft';
import { compareParagraphs, compareParagraphStructure, mergeTabStops, restoreSplitSelection, type DocumentChangePreview } from './paragraphs';
import { validateDrafts,validateRunText } from './validation';
import type { ActivityEntry } from '../ui/activity';
import { eventSchema, snapshotSchema, sectionFormatSchema, type SectionFormat, type BoundaryOperation, type ParagraphMoveOperation, type ProtectedParagraphSplit, type ProtectedParagraphMerge, type ImageOperation, type ReferenceOperation, type RevisionReviewOperation, type CommentOperation, type ObjectTextOperation, type EmbeddedPackageOperation, type RepeatSectionInsertOperation, type RepeatSectionOperation, type ShapeOperation, type TrackTextOperation, type MathOperation, type TableOperation, type Snapshot, type Paragraph, type Run, type ListDefinition, type CompoundListRestartOperation, type ListSetup, type ParagraphList, type Operation, type TextOperation, type StyleInfo, type StyleDefinition, type StyleParagraphProperty, type ParagraphFormat, type InlineStyle, type DraftFocus, type StructureAction, type DocumentEvent, type DefaultTabStopOperation } from './contracts';

export type HistoryControls = { undo: boolean; redo: boolean; undoLabel: string; redoLabel: string };
const historyTitle = {undo: '실행 취소', redo: '다시 실행'} as const;
const commentOperations = new Set(['add_comment', 'reply_comment', 'resolve_comment', 'reopen_comment']);
const trackedOperations = new Set(['track_run_text', 'track_run_bold', 'track_run_format', 'track_paragraph_alignment', 'track_paragraph_break', 'track_paragraph_merge']);

function styleParagraphFields(property:StyleParagraphProperty): Array<keyof ParagraphFormat> {
  switch(property) {
    case 'firstLine': return ['firstLine','hanging'];
    case 'line': return ['line','lineRule'];
    default: return [property];
  }
}

type StandaloneOperation = RepeatSectionInsertOperation | RepeatSectionOperation| EmbeddedPackageOperation| ReferenceOperation|CommentOperation|MathOperation|TableOperation|ParagraphMoveOperation|RevisionReviewOperation|ObjectTextOperation|ShapeOperation|TrackTextOperation|ProtectedParagraphSplit|ProtectedParagraphMerge|CompoundListRestartOperation|DefaultTabStopOperation;
type DraftCheckpoint = { lists:Array<[string,ListDefinition]>; standalone?:StandaloneOperation; image?:ImageOperation; boundary?: BoundaryOperation; headerParity?: boolean; sections:Array<[string,SectionFormat]>; styles: Array<[string,StyleDefinition]>; structure: string; drafts: Array<[string, TextOperation]>; selection?: TextSelection };
export interface DocumentView {
  recovery?(status: RecoveryStatus): void;
  composition?(active: boolean): void;
  history?(controls: HistoryControls): void;
  validation?(message: string): void;
  activity?(entry: ActivityEntry): void;
  paragraphChange?(entry: ActivityEntry, preview: DocumentChangePreview): void;
  render(snapshot: Snapshot, focus?: DraftFocus, preserveRemoteSelection?: 'history' | 'structure' | 'unchanged-text'): void;
  status(message: string, state: 'pending' | 'committed' | 'failed' | 'conflicted'): void;
  error(message: string, details?: string): void;
  canSave(enabled: boolean): void;
}

function previewCaptionMove<T>(items:T[], paragraph:(item:T)=>Paragraph|undefined, targetId:string, up:boolean):T[] {
  const index=items.findIndex(item=>paragraph(item)?.runs.some(run=>run.id===targetId));
  if(index<0)return items;
  const image=items[index], caption=items[index+1], neighbor=items[up?index-1:index+2];
  if(!image||!caption||!neighbor||!paragraph(caption)||!paragraph(neighbor))return items;
  const picture=paragraph(image)?.runs.find(run=>run.id===targetId)?.picture;
  if(!(up?picture?.moveCaptionUp:picture?.moveCaptionDown))return items;
  const reordered=items.slice();
  if(up) reordered.splice(index-1,3,image,caption,neighbor);
  else reordered.splice(index,3,neighbor,image,caption);
  return reordered;
}

// A failed write is never retried automatically. Keep drafts until the user
// explicitly reloads, including when the connection fails after a disk commit.
export class DocumentController {
  private snapshot?: Snapshot;
  private activitySequence = 0;
  private drafts = new Map<string, TextOperation>();
  private structureDraft?: StructureDraft;
  private expectedText = new Map<string, string>();
  private busy = false;
  private composing = false;
  private compositionSaves: Array<(saved: boolean) => void> = [];
  private blocked = true;
  private events?: Pick<EventSource, 'addEventListener' | 'onerror' | 'close'>;
  private disposed = false;
  private loading = false;
  private listDrafts=new Map<string,ListDefinition>();
  private standaloneDraft?:StandaloneOperation;
  private imageDraft?:ImageOperation;
  private boundaryDraft?: BoundaryOperation;
  private headerParityDraft?: boolean;
  private sectionDrafts=new Map<string,SectionFormat>();
  private styleDrafts=new Map<string,StyleDefinition>();
  private undoDraft: DraftCheckpoint[] = [];
  private redoDraft: DraftCheckpoint[] = [];
  private lastTyping?: { key: string; time: number };

  private recovery?: DraftRecovery;

  constructor(private view: DocumentView) {}

  private connectRecovery(snapshot: Snapshot): void {
    if (!this.view.recovery || new URLSearchParams(window.location.search).get('document') !== snapshot.id) return;
    this.recovery ??= new DraftRecovery(snapshot.id, () => {
      if (!this.snapshot || this.composing || this.draftError()) return;
      return JSON.stringify({ sessionId: this.snapshot.id, baseRevision: this.snapshot.revision, operations: this.pendingOperations() });
    }, this.view.recovery);
    void this.recovery.load();
  }

  enableRecovery(): void { void this.recovery?.enable(); }
  removeRecovery(): void { void this.recovery?.remove(); }
  retryRecovery(): void { void this.recovery?.flush(); }

  hasStructuralDraft(): boolean { return Boolean(this.structureDraft?.hasChanges()); }

  hasPendingEdits(): boolean {
    return this.listDrafts.size > 0 || this.standaloneDraft !== undefined || this.imageDraft !== undefined ||
      this.boundaryDraft !== undefined || this.headerParityDraft !== undefined || this.sectionDrafts.size > 0 ||
      this.styleDrafts.size > 0 || this.drafts.size > 0 || this.hasStructuralDraft();
  }

  hasDrafts(): boolean { return this.hasPendingEdits() || this.busy || this.composing; }

  private checkpoint(selection?: TextSelection): DraftCheckpoint {
    return { lists:[...this.listDrafts], standalone:this.standaloneDraft, image:this.imageDraft, boundary: this.boundaryDraft, headerParity: this.headerParityDraft, sections:[...this.sectionDrafts],styles:[...this.styleDrafts],structure: this.structureDraft!.capture(), drafts: [...this.drafts], selection };
  }
  private remember(before: DraftCheckpoint | undefined, key?: string, now = Date.now()): void {
    if (before) this.undoDraft.push(before);
    this.lastTyping = key ? { key, time: now } : undefined;
    this.redoDraft = [];
    if (before) this.trimDraftHistory();
  }
  private trimDraftHistory(): void {
    while (this.undoDraft.length + this.redoDraft.length > 10 || [...this.undoDraft, ...this.redoDraft].reduce((n, item) => n + (item.structure.length + JSON.stringify(item.drafts).length + JSON.stringify(item.styles).length + JSON.stringify(item.sections).length) * 2, 0) > 32 * 1024 * 1024) {
      if (this.undoDraft.length) this.undoDraft.shift(); else this.redoDraft.shift();
    }
  }
  edit(operation: TextOperation, selection?: TextSelection): void {
    if (this.snapshot?.protection || this.busy || this.loading || this.disposed || !this.structureDraft) return;
    if ((this.structureDraft.currentText(operation.targetId) ?? this.expectedText.get(operation.targetId)) === operation.text) return;
    const now = Date.now();
    const grouped = this.lastTyping?.key === operation.targetId && now - this.lastTyping.time <= 750;
    // The first edit already holds the undo state for this typing group.
    const before = grouped ? undefined : this.checkpoint(selection ?? {anchor:{runId:operation.targetId,offset:0},focus:{runId:operation.targetId,offset:0}});
    if (!this.structureDraft?.edit(operation.targetId, operation.text)) {
      const expectedText = this.expectedText.get(operation.targetId) ?? operation.expectedText;
      if (operation.text === expectedText) this.drafts.delete(operation.targetId);
      else this.drafts.set(operation.targetId, { ...operation, expectedText });
    }
    this.remember(before, operation.targetId, now);
    if (!this.blocked) this.view.status(this.hasDrafts() ? '미저장 변경' : '저장됨', this.hasDrafts() ? 'pending' : 'committed');
    this.updateSave();
  }

  canMoveBodyParagraph(direction: -1 | 1, selection: TextSelection): boolean {
    return !this.snapshot?.protection && !this.blocked && !this.busy && !this.loading && !this.disposed && !this.composing && !this.boundaryDraft && !this.imageDraft && !this.standaloneDraft &&
      Boolean(this.structureDraft?.canMoveBodyParagraph(direction, selection));
  }
  moveBodyParagraph(direction: -1 | 1, selection: TextSelection): boolean {
    if (!this.canMoveBodyParagraph(direction, selection) || !this.structureDraft) return false;
    const before = this.checkpoint(selection);
    const focus = this.structureDraft.moveBodyParagraph(direction, selection);
    if (!focus) return false;
    this.remember(before);
    this.view.render(this.preview(), focus);
    this.view.status('미저장 변경', 'pending');
    this.updateSave();
    return true;
  }
  changeStructure(action: StructureAction, runId: string, start: number, end: number, insertion?: string, selection?: TextSelection): boolean {
    if (this.snapshot?.protection || this.busy || this.loading || this.disposed || this.boundaryDraft || this.imageDraft || this.standaloneDraft) return false;
    const before = this.structureDraft && this.checkpoint(selection ?? {anchor:{runId,offset:start},focus:{runId,offset:end}});
    const focus = this.structureDraft?.change(action, runId, start, end, insertion);
    if (!focus || !this.structureDraft) return false;
    this.remember(before!);
    this.view.render(this.preview(), selection ? { ...focus, selection } : focus);
    if (!this.blocked) this.view.status('미저장 변경', 'pending');
    this.updateSave();
    return true;
  }

  composition(active: boolean): void {
    this.composing = active;
    this.view.composition?.(active);
    this.updateSave();
    if (!active && this.compositionSaves.length) {
      const waiting = this.compositionSaves.splice(0);
      void this.save().then(saved => { for (const finish of waiting) finish(saved); });
    }
  }
  replaceSelection(selection: TextSelection, text: string, inline = false, paragraphBreak = false): boolean {
    if (this.snapshot?.protection || this.busy || this.loading || this.disposed || this.boundaryDraft || this.imageDraft || this.standaloneDraft) return false;
    if (!inline && text==='\n' && selection.anchor.runId===selection.focus.runId && selection.anchor.offset===selection.focus.offset) {
      const paragraphs=this.structureDraft?.selectedParagraphs(selection)??[];
      const paragraph=paragraphs.length===1?paragraphs[0]:undefined;
      if(paragraph?.list && (paragraph.list.id || paragraph.list.key) && paragraph.runs.every(run=>run.text==='')) {
        return this.applyList(selection,{id:0,level:0});
      }
    }
    const before = this.structureDraft && this.checkpoint(selection);
    const focus = this.structureDraft?.replace(selection, text, inline, undefined, paragraphBreak);
    if (!focus || !this.structureDraft) return false;
    this.remember(before!);
    this.view.render(this.preview(), focus);
    if (!this.blocked) this.view.status('미저장 변경', 'pending');
    this.updateSave(); return true;
  }
  pasteRich(selection: TextSelection, paragraphs: ClipboardParagraph[]): boolean {
    if (this.snapshot?.protection || this.busy || this.loading || this.disposed || this.composing || this.boundaryDraft || this.imageDraft || this.standaloneDraft) return false;
    const before = this.structureDraft && this.checkpoint(selection);
    const focus=this.structureDraft?.replaceRich(selection,paragraphs);
    if (!focus || !this.structureDraft) return false;
    this.remember(before!);
    this.view.render(this.preview(),focus);
    if (!this.blocked) this.view.status('미저장 변경','pending');
    this.updateSave();return true;
  }
  copyLocalList(selection: TextSelection, text: string) {
    return this.structureDraft?.copyLocalList(selection, text);
  }
  pasteLocalList(selection: TextSelection, token: string, text: string): boolean {
    if (this.snapshot?.protection || this.busy || this.loading || this.disposed || this.composing || this.boundaryDraft ||
      this.imageDraft || this.standaloneDraft || !this.structureDraft) return false;
    const before = this.checkpoint(selection);
    const focus = this.structureDraft.pasteLocalList(selection, token, text);
    if (!focus) return false;
    this.remember(before);
    this.view.render(this.preview(), focus);
    if (!this.blocked) this.view.status('미저장 변경', 'pending');
    this.updateSave();
    return true;
  }
  pasteListTemplate(selection: TextSelection, token: string, template: ListClipboardTemplate, paragraphs: ClipboardParagraph[]): boolean {
    if (this.snapshot?.protection || this.busy || this.loading || this.disposed || this.composing || this.boundaryDraft ||
      this.imageDraft || this.standaloneDraft || !this.structureDraft || this.listDrafts.size >= 32) return false;
    const before = this.checkpoint(selection);
    const key = `list_${++this.activitySequence}`;
    const focus = this.structureDraft.pasteListTemplate(selection, token, template, paragraphs, key);
    if (!focus) return false;
    this.listDrafts.set(key,{...template.list,key});
    this.remember(before);
    this.view.render(this.preview(),focus);
    if (!this.blocked) this.view.status('미저장 변경','pending');
    this.updateSave();
    return true;
  }
  private preview():Snapshot {
    const snapshot=this.structureDraft!.snapshot([...this.listDrafts.values()]);
    const draft=this.imageDraft;
    let blocks=snapshot.blocks;
    if(draft?.type==='update_image'&&(draft.image.action==='align'||draft.image.action==='set_placement')){
      const image=draft.image;
      const settings=image.action==='align'?{align:image.align}:{
        placement:image.placement,horizontalOffsetEmu:image.placement==='floating_offset'?image.horizontalOffsetEmu:undefined,
        verticalOffsetEmu:image.placement==='floating_offset'?image.verticalOffsetEmu:undefined,
      };
      blocks=blocks.map(block=>{
        if(block.type!=='paragraph'||!block.paragraph.runs.some(run=>run.id===draft.targetId))return block;
        const paragraph=block.paragraph;
        const layout=image.action==='align'?{...paragraph.layout,align:image.align}:paragraph.layout;
        return {...block,paragraph:{...paragraph,layout,runs:paragraph.runs.map(run=>
          run.id===draft.targetId&&run.picture?{...run,picture:{...run.picture,...settings,
            ...(run.picture.importedAnchor&&image.action==='set_placement'&&image.placement==='floating_offset'&&image.verticalOffsetEmu===undefined
              ?{verticalOffsetEmu:run.picture.verticalOffsetEmu}:{}),
          }}:run,
        )}};
      });
    }
    if(draft?.type==='move_picture_caption_up'||draft?.type==='move_picture_caption_down'){
      const up=draft.type==='move_picture_caption_up';
      const reordered=previewCaptionMove(blocks,block=>block.type==='paragraph'?block.paragraph:undefined,draft.targetId,up);
      blocks=reordered!==blocks?reordered:blocks.map(block=>{
        if(block.type!=='table')return block;
        for(const [rowIndex,row] of block.rows.entries()){
          for(const [cellIndex,cell] of row.cells.entries()){
            const paragraphs=previewCaptionMove(cell.paragraphs,paragraph=>paragraph,draft.targetId,up);
            if(paragraphs===cell.paragraphs)continue;
            const cells=row.cells.slice();
            cells[cellIndex]={...cell,paragraphs};
            const rows=block.rows.slice();
            rows[rowIndex]={...row,cells};
            return {...block,rows};
          }
        }
        return block;
      });
    }
    if(draft?.type==='move_picture_caption_previous_cell'||draft?.type==='move_picture_caption_next_cell'){
      const previous=draft.type==='move_picture_caption_previous_cell';
      blocks=blocks.map(block=>{
        if(block.type!=='table')return block;
        const rows=block.rows.map(row=>{
          const sourceIndex=row.cells.findIndex(cell=>cell.paragraphs[0]?.runs.some(run=>run.id===draft.targetId));
          const source=row.cells[sourceIndex];
          if(!source)return row;
          const picture=source.paragraphs[0]?.runs.find(run=>run.id===draft.targetId)?.picture;
          const destinationIndex=sourceIndex+(previous?-1:1);
          const destination=row.cells[destinationIndex];
          if(!destination||!(previous?picture?.moveCaptionPreviousCell:picture?.moveCaptionNextCell))return row;
          const cells=row.cells.slice();
          cells[sourceIndex]={...source,paragraphs:destination.paragraphs};
          cells[destinationIndex]={...destination,paragraphs:source.paragraphs};
          return {...row,cells};
        });
        return {...block,rows};
      });
    }
    const defaultTabStop=this.standaloneDraft?.type==='update_default_tab_stop'
      ? this.standaloneDraft.defaultTabStop : snapshot.defaultTabStop;
    return {...snapshot,blocks,defaultTabStop,evenAndOddHeaders:this.headerParityDraft??this.snapshot?.evenAndOddHeaders,sections:this.sections()};
  }
  sections(){return previewSections(this.snapshot?.sections??[],this.sectionDrafts);}
  replaceSearchMatches(ranges:TextSelection[],replacement:string):boolean {
    if(this.snapshot?.protection||this.blocked||this.loading||this.busy||this.disposed||this.composing||this.boundaryDraft||this.imageDraft||this.standaloneDraft||
      !this.structureDraft||!this.snapshot||ranges.length===0||ranges.length>200||replacement.length>200||validateRunText(replacement)) return false;
    const before=this.checkpoint();
    let focus:DraftFocus|undefined;
    // Search provides non-overlapping ranges in document order. Reversing keeps
    // offsets in preceding portions of a run valid until they are replaced.
    for(const range of [...ranges].reverse()){
      focus=this.structureDraft.replace(range,replacement,true);
      if(!focus){this.structureDraft.restore(before.structure);return false;}
    }
    if(validateDrafts(this.snapshot.id,this.snapshot.revision,this.pendingOperations())){
      this.structureDraft.restore(before.structure);
      return false;
    }
    this.remember(before);
    this.view.render(this.preview(),focus);
    this.view.status('미저장 변경','pending');
    this.updateSave();
    return true;
  }
  pendingTable(): boolean { return this.standaloneDraft?.type === 'update_table'; }
  editTable(operation: TableOperation): boolean { return this.editStandalone(operation); }
  pendingStandalone(): boolean { return Boolean(this.standaloneDraft); }
  pendingParagraphSplit(): boolean {
    return this.standaloneDraft?.type === 'split_note_paragraph' ||
      this.standaloneDraft?.type === 'split_section_paragraph' || this.standaloneDraft?.type === 'split_layout_paragraph' ||
      this.standaloneDraft?.type === 'track_paragraph_break';
  }
  pendingProtectedParagraphEdit(): boolean {
    return this.pendingParagraphSplit() || this.standaloneDraft?.type === 'merge_section_paragraph';
  }
  mergeProtectedSectionParagraph(run:Run): boolean {
    return Boolean(run.mergeSectionParagraph) && this.editStandalone({type:'merge_section_paragraph',targetId:run.id,expectedText:run.text,text:''});
  }
  splitProtectedParagraph(run:Run, offset:number): boolean {
    if (run.splitSectionParagraph) return this.stageParagraphSplit('split_section_paragraph',run,offset);
    if (run.splitLayoutParagraph) return this.stageParagraphSplit('split_layout_paragraph',run,offset);
    return Boolean(run.splitNoteParagraph) && this.stageParagraphSplit('split_note_paragraph',run,offset);
  }
  trackParagraphBreak(run:Run, offset:number): boolean {
    return Boolean(run.breakTrackable) && this.stageParagraphSplit('track_paragraph_break',run,offset);
  }
  private stageParagraphSplit(type:ProtectedParagraphSplit['type']|'track_paragraph_break',run:Run,offset:number): boolean {
    if (offset<=0 || offset>=run.text.length) return false;
    if (typeof Intl.Segmenter==='function' &&
      !Array.from(new Intl.Segmenter().segment(run.text)).some(segment=>segment.index===offset)) return false;
    return this.editStandalone({type,targetId:run.id,expectedText:run.text,text:run.text.slice(0,offset)});
  }
  editStandalone(operation:StandaloneOperation): boolean {
    const protection = this.snapshot?.protection;
    if (protection === 'readOnly' || protection === 'forms') return false;
    if (protection === 'comments' && !commentOperations.has(operation.type)) return false;
    if (protection === 'trackedChanges' && !trackedOperations.has(operation.type)) return false;
    if(this.blocked||this.loading||this.disposed||!this.structureDraft||this.hasDrafts())return false;
    this.remember(this.checkpoint());
    this.standaloneDraft=operation;
    this.view.render(this.preview());
    this.view.status('미저장 변경','pending');
    this.updateSave();
    return true;
  }
  pendingImage(): boolean { return Boolean(this.imageDraft); }
  editImage(operation:ImageOperation): boolean {
    if(this.snapshot?.protection||this.blocked||this.loading||this.disposed||!this.structureDraft||this.hasDrafts())return false;
    this.remember(this.checkpoint());
    this.imageDraft=operation;
    this.view.render(this.preview());
    this.view.status('미저장 변경','pending');
    this.updateSave();
    return true;
  }
  pendingBoundary(): BoundaryOperation | undefined { return this.boundaryDraft; }
  editBoundary(operation: BoundaryOperation): boolean {
    if (this.snapshot?.protection || this.blocked || this.busy || this.loading || this.disposed || this.composing || !this.structureDraft ||
        this.hasDrafts()) return false;
    const before = this.checkpoint();
    this.boundaryDraft = operation;
    this.remember(before);
    this.view.render(this.preview());
    this.view.status('미저장 변경', 'pending');
    this.updateSave();
    return true;
  }
  editHeaderParity(enabled: boolean): boolean {
    if (this.snapshot?.protection || this.blocked || this.busy || this.loading || this.disposed || this.composing ||
        !this.structureDraft || this.snapshot?.evenAndOddHeaders === undefined ||
        enabled === (this.headerParityDraft ?? this.snapshot.evenAndOddHeaders)) return false;
    const before = this.checkpoint();
    this.headerParityDraft = enabled === this.snapshot.evenAndOddHeaders ? undefined : enabled;
    this.remember(before);
    this.view.render(this.preview());
    this.view.status(this.hasDrafts() ? '미저장 변경' : '저장됨', this.hasDrafts() ? 'pending' : 'committed');
    this.updateSave();
    return true;
  }
  editSection(id:string,format:SectionFormat):boolean {
   if(this.snapshot?.protection||this.blocked||this.busy||this.loading||this.disposed||this.composing||this.boundaryDraft||this.imageDraft||this.standaloneDraft||!this.structureDraft)return false;
   const original=this.snapshot?.sections?.find(section=>section.id===id);if(!original?.editable||!Object.keys(format).length||!sectionFormatSchema.safeParse(format).success)return false;
   const previous=this.sectionDrafts.get(id),merged={...previous,...format};
   if(format.headerFooters){const slots=new Map((previous?.headerFooters??[]).map(slot=>[slot.kind+':'+slot.variant,slot]));for(const slot of format.headerFooters)slots.set(slot.kind+':'+slot.variant,slot);merged.headerFooters=[...slots.values()];}
   if(validateSection(previewSection(original,merged)))return false;
   const before=this.checkpoint();this.sectionDrafts.set(id,merged);this.remember(before);this.view.render(this.preview());this.view.status('미저장 변경','pending');this.updateSave();return true;
  }
  styles():StyleInfo[] {
    const styles=new Map((this.snapshot?.styles??[]).map(style=>[style.id,style]));
    for(const definition of this.styleDrafts.values()) {
      const original=styles.get(definition.id),paragraph={...original?.paragraph,...definition.paragraph};
      for(const property of definition.clearParagraph??[]) {
        for(const field of styleParagraphFields(property))delete paragraph[field];
      }
      if(definition.paragraph?.tabs)paragraph.tabs=mergeTabStops(original?.paragraph?.tabs,definition.paragraph.tabs);
      if(definition.paragraph?.firstLine!==undefined)delete paragraph.hanging;
      if(definition.paragraph?.hanging!==undefined)delete paragraph.firstLine;
      const run={...(definition.run?.reset?{}:original?.run),...definition.run};
      if(definition.run?.latinFont)run.font=definition.run.latinFont;
      if(definition.run?.font)run.eastAsiaFont=definition.run.eastAsiaFont??definition.run.font;
      styles.set(definition.id,{id:definition.id,outlineLevel:original?.outlineLevel,name:definition.name??original?.name??definition.id,kind:definition.kind,editable:original?.editable??true,
        basedOn:definition.basedOn??original?.basedOn,nextStyleId:definition.nextStyleId??original?.nextStyleId,nextStyleProtected:original?.nextStyleProtected,run,paragraph});
    }
    return [...styles.values()];
  }
  editStyle(definition:StyleDefinition):boolean {
    if(this.snapshot?.protection||this.busy||this.loading||this.disposed||this.composing||!this.structureDraft)return false;
    const before=this.checkpoint();const previous=this.styleDrafts.get(definition.id);
    const paragraph=definition.paragraph||definition.clearParagraph?.length?{...previous?.paragraph,...definition.paragraph}:previous?.paragraph;
    const clearParagraph=new Set(previous?.clearParagraph);
    for(const property of clearParagraph) {
      if(styleParagraphFields(property).some(field=>definition.paragraph?.[field]!==undefined))clearParagraph.delete(property);
    }
    for(const property of definition.clearParagraph??[]) {
      clearParagraph.add(property);
      if(paragraph)for(const field of styleParagraphFields(property))delete paragraph[field];
    }
    if(definition.paragraph?.tabs&&paragraph)paragraph.tabs=mergeTabStops(previous?.paragraph?.tabs,definition.paragraph.tabs);
    if(definition.paragraph?.firstLine!==undefined&&paragraph)delete paragraph.hanging;
    if(definition.paragraph?.hanging!==undefined&&paragraph)delete paragraph.firstLine;
    const run=definition.run?{...(definition.run.reset?{}:previous?.run),...definition.run}:previous?.run;
    if(definition.run?.font&&run){
      if(definition.run.latinFont===undefined)delete run.latinFont;
      if(definition.run.eastAsiaFont===undefined)delete run.eastAsiaFont;
    }
    this.styleDrafts.set(definition.id,{...previous,...definition,run,
      paragraph:paragraph&&Object.keys(paragraph).length?paragraph:undefined,
      clearParagraph:clearParagraph.size?[...clearParagraph]:undefined});
    this.remember(before);if(!this.blocked)this.view.status('미저장 변경','pending');this.updateSave();return true;
  }
  hasStyleDrafts():boolean {return this.styleDrafts.size>0 || this.pendingOperations().some(op=>op.type==='replace_paragraphs'&&op.paragraphs.some(p=>p.format?.styleId!==undefined||p.runs.some(r=>r.style?.styleId!==undefined)));}
  formatParagraph(selection:TextSelection,format:ParagraphFormat):boolean {
    if(this.snapshot?.protection||this.busy||this.loading||this.disposed||this.composing||!this.structureDraft)return false;
    const before=this.checkpoint(selection),focus=this.structureDraft.formatParagraph(selection,format);
    if(!focus)return false;this.remember(before);this.view.render(this.preview(),focus);
    if(!this.blocked)this.view.status('미저장 변경','pending');this.updateSave();return true;
  }
  applyList(selection: TextSelection, list: ParagraphList | ListSetup): boolean {
    if(this.snapshot?.protection||this.busy||this.loading||this.disposed||this.composing||!this.structureDraft)return false;
    const before=this.checkpoint(selection);
    let reference:ParagraphList;
    let definition:ListDefinition|undefined;
    if ('sourceId' in list) {
      const selected=this.structureDraft.selectedParagraphs(selection);
      if (!selected.length || selected.some(p=>p.list?.id!==list.sourceId || (p.list.level??0)!==(list.level??0))) return false;
    }
    if ('kind' in list || 'sourceId' in list) {
      definition={...list,key:`list_${++this.activitySequence}`};
      reference={key:definition.key,level:'sourceId' in list?list.level??0:0};
    } else reference=list;
    const focus=this.structureDraft.formatParagraph(selection,{list:reference});
    if(!focus)return false;
    if(definition)this.listDrafts.set(definition.key,definition);
    this.remember(before);
    this.view.render(this.preview(),focus);
    if(!this.blocked)this.view.status('미저장 변경','pending');
    this.updateSave();return true;
  }
  changeListLevel(selection: TextSelection, delta: number): boolean {
    if(this.snapshot?.protection||this.busy||this.loading||this.disposed||this.composing||!this.structureDraft)return false;
    const paragraphs=this.structureDraft.selectedParagraphs(selection);
    if(!paragraphs.length || paragraphs.some(p=>!p.list||!p.list.id&&!p.list.key||(p.list.level??0)+delta<0||(p.list.level??0)+delta>8))return false;
    const before=this.checkpoint(selection);
    for(const p of paragraphs) {
      const point={runId:p.runs[0]!.id,offset:0};
      this.structureDraft.formatParagraph({anchor:point,focus:point},{list:{...p.list,level:(p.list!.level??0)+delta}});
    }
    this.remember(before);
    this.view.render(this.preview(),{runId:selection.focus.runId,start:selection.focus.offset,end:selection.focus.offset,selection});
    if(!this.blocked)this.view.status('미저장 변경','pending');
    this.updateSave();return true;
  }
  selectedParagraphs(selection:TextSelection) {return this.structureDraft?.selectedParagraphs(selection)??[];}
  format(selection: TextSelection, style: InlineStyle): boolean {
    if(this.snapshot?.protection||this.busy||this.loading||this.disposed||this.composing||!this.structureDraft)return false;
    const before=this.checkpoint(selection),focus=this.structureDraft.format(selection,style);
    if(!focus)return false;
    this.remember(before);this.view.render(this.preview(),focus);
    if(!this.blocked)this.view.status('미저장 변경','pending');this.updateSave();return true;
  }
  selectedRuns(selection:TextSelection){return this.structureDraft?.selectedRuns(selection)??[];}
  richSelection(selection: TextSelection): ClipboardParagraph[] | undefined {return this.structureDraft?.selectedRich(selection);}
  deleteSelection(selection: TextSelection, direction: 'backward' | 'forward', word: boolean): boolean {
    const range = this.structureDraft?.deletion(selection, direction, word ? 'word' : 'grapheme');
    return Boolean(range && this.replaceSelection(range, ''));
  }
  refreshSelection(selection: TextSelection): void {
    if (this.structureDraft) this.view.render(this.preview(), { runId: selection.focus.runId, start: selection.focus.offset, end: selection.focus.offset, selection });
  }
  selectionText(selection: TextSelection): string | undefined { return this.structureDraft?.selectedText(selection); }

  private pendingOperations(): Operation[] {
    const text = [...this.drafts.values()].filter(op => !this.structureDraft?.ownsOriginal(op.targetId));
    const parity: Operation[] = this.headerParityDraft === undefined ? [] :
      [{type:'update_header_parity',evenAndOddHeaders:this.headerParityDraft}];
    return [...(this.standaloneDraft?[this.standaloneDraft]:[]),...(this.imageDraft?[this.imageDraft]:[]),...this.boundaryDraft ? [this.boundaryDraft] : [],...parity,...[...this.listDrafts.values()].map(listDefinition=>({type:"define_list" as const,listDefinition})),...[...this.sectionDrafts].map(([sectionId,section])=>({type:'update_section' as const,sectionId,section})),...[...this.styleDrafts.values()].map(styleDefinition=>({type:'define_style' as const,styleDefinition})),...text, ...this.structureDraft?.operations() ?? []];
  }
  private resetDraft(snapshot: Snapshot): void {
    this.listDrafts.clear();this.drafts.clear();this.styleDrafts.clear();this.sectionDrafts.clear();this.headerParityDraft=undefined;this.boundaryDraft=undefined;this.imageDraft=undefined;this.standaloneDraft=undefined;
    this.undoDraft = []; this.redoDraft = []; this.lastTyping = undefined;
    this.structureDraft = new StructureDraft(snapshot);
    this.expectedText.clear();
    for (const block of snapshot.blocks) {
      const paragraphs = block.type === 'paragraph' ? [block.paragraph] : block.rows.flatMap(r => r.cells.flatMap(c => c.paragraphs));
      for (const p of paragraphs) for (const run of p.runs) this.expectedText.set(run.id, run.text);
    }
  }

  async load(observed?: DocumentEvent): Promise<void> {
    if (this.busy || this.loading || this.disposed || this.composing) return;
    this.loading = true;
    this.disconnect();
    this.blocked = true;
    this.updateSave();
    this.view.status('문서를 불러오는 중', 'pending');
    try {
      const snapshot = await this.request('/api/docx');
      if (this.disposed) return;
      const remoteSelection = observed && snapshot.revision === observed.revision
        ? (observed.historyDirection ? 'history' : observed.textOnly ? 'unchanged-text' : 'structure') : undefined;
      if (observed && this.snapshot && snapshot.revision === observed.revision && observed.actor === 'ai') {
        const structuralChanges = observed.textOnly ? [] : compareParagraphStructure(this.snapshot, snapshot);
        const changes = (structuralChanges.length ? structuralChanges : compareParagraphs(this.snapshot, snapshot, observed.textOnly===true)).slice(0, 60);
        for (const [index, change] of changes.entries()) {
          this.view.paragraphChange?.({
            id: index === 0 ? `event:${observed.sequence}` : `event:${observed.sequence}:${change.key}`, actor: 'ai', state: 'committed',
            title: observed.historyDirection ? historyTitle[observed.historyDirection] : change.structure === 'split' ? source('docxParagraphSplitActivity') : change.structure === 'merge' ? source('docxParagraphMergeActivity') : '텍스트 변경', location: change.label, revision: observed.revision,
          }, { ...change, session: snapshot.id, revision: observed.revision });
        }
      }
      this.snapshot = snapshot;
      this.resetDraft(snapshot);
      this.blocked = false;
      this.view.error('');
      this.view.render(snapshot, undefined, remoteSelection);
      this.view.status('저장됨', 'committed');
      this.connect(snapshot);
      this.connectRecovery(snapshot);
    } catch (error) { this.fail(error); }
    finally { this.loading = false; this.updateSave(); }
  }

  async save(): Promise<boolean> {
    if (this.composing && !this.blocked && !this.disposed) {
      return new Promise(resolve => { this.compositionSaves.push(resolve); });
    }
    if (this.blocked || this.busy || this.composing || this.loading || this.disposed || !this.snapshot || this.draftError()) return false;
    const hasChanges = this.hasDrafts();
    if (this.snapshot.protection && !hasChanges) return false;
    this.busy = true;
    this.disconnect();
    this.updateSave();
    this.view.status(hasChanges ? '저장 중' : source('checkingSave'), 'pending');
    const activityId = `local:${++this.activitySequence}`;
    if (hasChanges) this.view.activity?.({ id: activityId, actor: 'human', state: 'pending', title: `본문·표 ${this.pendingOperations().length}개 수정` });
    try {
      let snapshot = this.snapshot;
      const draft = this.standaloneDraft;
      const splitId = this.pendingParagraphSplit() && draft && 'targetId' in draft ? draft.targetId : undefined;
      const splitIndex = splitId ? snapshot.blocks.findIndex(block=>block.type==='paragraph'&&block.paragraph.runs.some(run=>run.id===splitId)) : -1;
      const mergeIndex = draft?.type==='merge_section_paragraph'
        ? snapshot.blocks.findIndex(block=>block.type==='paragraph' && block.paragraph.runs.some(run=>run.id===draft.targetId)) : -1;
      const previousParagraph = mergeIndex>0 ? snapshot.blocks[mergeIndex-1] : undefined;
      const mergeRunCount = previousParagraph?.type==='paragraph' ? previousParagraph.paragraph.runs.length : 0;
      if (hasChanges) {
        if (this.recovery) {
          await this.recovery.flush();
          if (this.disposed) return false;
        }
        snapshot = await this.request('/api/docx/operations', {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ sessionId: snapshot.id, baseRevision: snapshot.revision, operations: this.pendingOperations() }),
        });
      } else { await confirmSavedDocument(snapshot); }
      if (this.disposed) return false;
      this.snapshot = snapshot;
      if (hasChanges) {
        this.view.activity?.({ id: activityId, actor: 'human', state: 'committed', title: '본문·표 텍스트 저장', revision: snapshot.revision });
        const first=snapshot.blocks[0];
        const right = splitIndex>=0 ? snapshot.blocks[splitIndex+1] : undefined;
        const newRun=right?.type==='paragraph' ? right.paragraph.runs[0] : this.standaloneDraft?.type==='update_table' &&
          this.standaloneDraft.table.action==='insert_body_paragraph_before' && first?.type==='paragraph'
          ? first.paragraph.runs[0] : undefined;
        const merged = mergeIndex>0 ? snapshot.blocks[mergeIndex-1] : undefined;
        const join = merged?.type==='paragraph' ? merged.paragraph.runs[mergeRunCount-1] : undefined;
        this.resetDraft(snapshot);
        this.view.render(snapshot,join?{runId:join.id,start:join.text.length,end:join.text.length}:
          newRun?{runId:newRun.id,start:0,end:0}:undefined);
      }
      this.view.status('저장됨', 'committed');
      this.connect(snapshot);
      return true;
    } catch (error) {
      if (hasChanges) this.view.activity?.({ id: activityId, actor: 'human', state: 'uncertain', title: '저장 결과 확인 필요' });
      this.fail(error);
      return false;
    }
    finally { this.busy = false; this.updateSave(); }
  }

  async restore(direction: 'undo' | 'redo', selection?: TextSelection): Promise<boolean> {
    if (this.blocked || this.busy || this.loading || this.composing || this.disposed || !this.snapshot || !this.structureDraft) return false;
    const from = direction === 'undo' ? this.undoDraft : this.redoDraft;
    const to = direction === 'undo' ? this.redoDraft : this.undoDraft;
    if (from.length) {
      const saved = from.pop()!;
      to.push(this.checkpoint(selection)); this.trimDraftHistory();
      this.structureDraft.restore(saved.structure); this.drafts = new Map(saved.drafts); this.styleDrafts=new Map(saved.styles); this.sectionDrafts=new Map(saved.sections); this.headerParityDraft=saved.headerParity; this.boundaryDraft=saved.boundary; this.imageDraft=saved.image; this.standaloneDraft=saved.standalone; this.listDrafts=new Map(saved.lists); this.lastTyping = undefined;
      const point = saved.selection?.focus;
      this.view.render(this.preview(), point ? {runId:point.runId,start:point.offset,end:point.offset,selection:saved.selection} : undefined);
      this.view.status(this.hasDrafts() ? '미저장 변경' : '저장됨', this.hasDrafts() ? 'pending' : 'committed');
      this.updateSave(); return true;
    }
    // A local draft must never cause a second undo against the saved document.
    if (this.snapshot.protection || this.hasDrafts() || !this.snapshot.history?.[direction]) return false;
    this.busy = true; this.disconnect(); this.updateSave(); this.view.status('저장 중','pending');
    const activityId = `local:${++this.activitySequence}`;
    this.view.activity?.({id:activityId,actor:'human',state:'pending',title:historyTitle[direction]});
    try {
      const previous = this.snapshot;
      const next = await this.request('/api/docx/history',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({sessionId:previous.id,baseRevision:previous.revision,direction})});
      if (this.disposed) return false;
      const restored = selection && restoreSplitSelection(previous, next, selection);
      const point = restored?.focus;
      this.snapshot = next;
      this.resetDraft(next);
      this.view.render(next, point ? {runId:point.runId,start:point.offset,end:point.offset,selection:restored} : undefined);
      this.view.status('저장됨','committed');
      this.view.activity?.({id:activityId,actor:'human',state:'committed',title:historyTitle[direction],revision:next.revision});
      this.connect(next);return true;
    } catch(error) {
      this.view.activity?.({id:activityId,actor:'human',state:'uncertain',title:'이력 복원 결과 확인 필요'});this.fail(error);return false;
    } finally {this.busy=false;this.updateSave();}
  }

  async exportCopy(name: string): Promise<DownloadedFile | undefined> {
    if (this.disposed || this.busy || this.loading || this.composing || !this.snapshot || this.draftError()) return;
    this.busy=true; this.updateSave();
    try {
      return await exportDOCXCopy({sessionId:this.snapshot.id,baseRevision:this.snapshot.revision,operations:this.pendingOperations(),name});
    } finally {this.busy=false;this.updateSave();}
  }

  async download(): Promise<DownloadedFile | undefined> {
    if ((!this.snapshot?.protection || this.hasDrafts()) && !await this.save()) return;
    if (!this.snapshot || this.disposed || this.blocked || this.hasDrafts()) return;
    const checkpoint = this.snapshot;
    this.busy = true;
    this.disconnect();
    this.updateSave();
    this.view.status(source('preparingDownload'), 'pending');
    try {
      const file = await downloadSavedDocument(checkpoint, 'docx');
      if (this.disposed || this.blocked || this.drafts.size || this.snapshot.id !== checkpoint.id || this.snapshot.revision !== checkpoint.revision) return;
      this.view.status('저장됨', 'committed');
      return file;
    } catch (error) {
      if (error instanceof DocumentFileError && error.status === 409) this.fail(error);
      else { this.view.status('저장됨', 'committed'); throw error; }
    } finally {
      this.busy = false;
      this.updateSave();
      if (!this.blocked && !this.disposed && this.snapshot) this.connect(this.snapshot);
    }
  }

  private async request(url: string, init?: RequestInit): Promise<Snapshot> {
    const response = await fetch(scopedDocumentURL(url), { ...init, credentials: 'same-origin', cache: 'no-store' });
    if (!response.ok) {
      let details = '';
      try { const parsed = errorResponseSchema.safeParse(await response.json()); if (parsed.success) details = parsed.data.error; } catch { /* Keep the recovery message if the response is unreadable. */ }
      const error = new Error(response.status === 409
      ? '문서 리비전 충돌 또는 외부 변경이 있습니다. 입력 내용을 복사한 뒤 다시 불러오세요.'
      : '문서를 읽거나 저장하지 못했습니다. 입력 내용을 복사한 뒤 다시 불러오세요.') as Error & { details?: string; conflict?: boolean };
      error.details = details; error.conflict = response.status === 409; throw error;
    }
    return snapshotSchema.parse(await response.json());
  }

  private connect(snapshot: Snapshot): void {
    this.disconnect();
    const events = documentEvents(scopedDocumentURL(`/api/docx/events?session=${encodeURIComponent(snapshot.id)}&after=${snapshot.sequence}`));
    this.events = events;
    events.addEventListener('docx', (raw) => {
      if (this.events !== events || this.disposed) return;
      try {
        const event = eventSchema.parse(JSON.parse((raw as MessageEvent<string>).data));
        if (event.type === 'docx.committed' && event.revision > (this.snapshot?.revision ?? 0)) {
          this.view.activity?.({ id: `event:${event.sequence}`, actor: event.actor === 'ai' ? 'ai' : 'human', state: 'committed',
            title: event.historyDirection ? historyTitle[event.historyDirection] : '본문·표 텍스트 저장', revision: event.revision });
        }
        if (event.type === 'docx.reload' || event.revision > (this.snapshot?.revision ?? 0)) {
          if (this.hasDrafts()) {
            this.fail(new Error('다른 편집이 저장되었습니다. 입력 내용을 복사한 뒤 다시 불러오세요.'), true);
          } else { void this.load(event.type === 'docx.committed' ? event : undefined); }
        }
      } catch (error) { this.fail(error); }
    });
    events.onerror = () => {
      if (this.events === events && !this.disposed) this.fail(new Error('문서 연결이 끊겼습니다. 입력 내용을 복사한 뒤 다시 불러오세요.'));
    };
  }

  private fail(error: unknown, conflict = false): void {
    this.blocked = true;
    this.cancelCompositionSaves();
    this.disconnect();
    const conflicted = conflict || error instanceof Error && Boolean((error as Error & { conflict?: boolean }).conflict);
    this.view.status(conflicted ? '편집 충돌 · 다시 불러오기 필요' : '편집 중단 · 다시 불러오기 필요', conflicted ? 'conflicted' : 'failed');
    this.view.error(error instanceof Error ? error.message : '문서 처리에 실패했습니다.', error instanceof Error ? ((error as Error & { details?: string }).details || error.message) : String(error));
    this.updateSave();
  }
  private disconnect(): void { this.events?.close(); this.events = undefined; }
  private draftError(): string {
    const styles=new Map(this.styles().map(style=>[style.id,style]));
    for(const changed of this.styleDrafts.values()) {
      const visited=new Set<string>();let id:string|undefined=changed.id;
      while(id&&styles.has(id)) {
        if(visited.has(id)||visited.size>=32)return '스타일 상속이 순환하거나 너무 깊습니다. 기준 스타일을 수정하세요.';
        visited.add(id);id=styles.get(id)?.basedOn;
      }
    }
    return validateDrafts(this.snapshot?.id ?? '', this.snapshot?.revision ?? 0, this.pendingOperations());
  }
  private updateSave(): void {
    const error = this.draftError();
    const available = !this.blocked && !this.busy && !this.loading && !this.composing && !this.disposed;
    const actor = (value?: string) => value === 'ai' ? 'AI 확정 작업' : '사람 확정 작업';
    this.view.history?.({
      undo: available && (this.undoDraft.length > 0 || !this.snapshot?.protection && !this.hasDrafts() && Boolean(this.snapshot?.history?.undo)),
      redo: available && (this.redoDraft.length > 0 || !this.snapshot?.protection && !this.hasDrafts() && Boolean(this.snapshot?.history?.redo)),
      undoLabel: this.undoDraft.length ? '미저장 초안' : actor(this.snapshot?.history?.undoActor),
      redoLabel: this.redoDraft.length ? '미저장 초안' : actor(this.snapshot?.history?.redoActor),
    });
    if (!this.composing && !this.loading && !this.busy && !error) this.recovery?.schedule();
    this.view.validation?.(error);
    this.view.canSave(!this.blocked && !this.busy && this.hasDrafts() && !this.composing && !error);
  }
  private cancelCompositionSaves(): void {
    for (const finish of this.compositionSaves.splice(0)) finish(false);
  }
  dispose(): void { if (this.disposed) return; this.recovery?.dispose(); this.disposed = true; this.cancelCompositionSaves(); this.disconnect(); }
}
