import { z } from 'zod';

const proofingLanguageSchema = z.string().min(1).max(35).regex(/^[A-Za-z0-9]+(?:-[A-Za-z0-9]+)*$/).optional();
const baseStyleSchema = z.object({proofingLanguage:proofingLanguageSchema,eastAsiaProofingLanguage:proofingLanguageSchema,styleId:z.string().max(120).optional(),bold:z.boolean().optional(),italic:z.boolean().optional(),underline:z.boolean().optional(),strike:z.boolean().optional(),color:z.string().regex(/^#[0-9a-f]{6}$/i).optional(),font:z.string().max(120).optional(),eastAsiaFont:z.string().max(120).optional(),sizeHalfPoints:z.number().int().min(8).max(288).optional(),highlight:z.string().max(40).optional(),vertical:z.string().max(20).optional()});
const bookmarkName=z.string().regex(/^(?:[A-Za-z][A-Za-z0-9_]{0,39}|_Ref[0-9]{1,36})$/i);
const fractionSchema = z.object({numerator:z.string().max(1027),denominator:z.string().max(1027)});
const nestedMathSchema = fractionSchema.extend({kind:z.enum(['root_fraction','fraction_root_numerator','fraction_root_denominator'])});
const matrixCellSchema=z.string().min(1).max(256);
const matrixRowSchema=z.array(matrixCellSchema).min(2).max(4);
const matrixSchema=z.array(matrixRowSchema).min(2).max(4).refine(rows=>rows.every(row=>row.length===rows[0]?.length));
export type MathMatrix=z.infer<typeof matrixSchema>;

export const cropInset=z.number().int().min(0).max(99000);
const cropSchema=z.object({left:cropInset,top:cropInset,right:cropInset,bottom:cropInset})
  .refine(crop=>crop.left+crop.right<=99000&&crop.top+crop.bottom<=99000);
const pictureAlignmentSchema=z.enum(['start','center','end']);
const picturePlacementSchema=z.enum(['inline','floating_left','floating_center','floating_right','floating_offset','square_left','square_right']);
const pictureRotationSchema=z.union([z.literal(0),z.literal(90),z.literal(180),z.literal(270)]);
const chartFrameSchema=z.object({
  widthEmu:z.number().int().min(1).max(18288000),heightEmu:z.number().int().min(1).max(18288000),
  maxWidthEmu:z.number().int().min(9525).max(18288000).optional(),
});
const rectangleSchema=z.object({
  widthEmu:z.number().int().min(1).max(18288000),heightEmu:z.number().int().min(1).max(18288000),
  fill:z.string().regex(/^[0-9a-f]{6}$/i),stroke:z.string().regex(/^[0-9a-f]{6}$/i),
});
const lineSchema=z.object({
  widthEmu:z.number().int().min(12700).max(18288000),heightEmu:z.number().int().min(12700).max(18288000),
  stroke:z.string().regex(/^[0-9a-f]{6}$/i),
});
const chartSeriesSchema=z.array(z.object({name:z.string().max(256).optional(),values:z.array(z.string().min(1).max(64)).min(1).max(32)})).min(1).max(8);
const controlDateFormatSchema = z.enum(['yyyy-MM-dd','yyyy.MM.dd','MM/dd/yyyy']);
export type ControlDateFormat = z.infer<typeof controlDateFormatSchema>;
const shapeGroupBoundsSchema=z.object({
  x:z.number().int(),y:z.number().int(),width:z.number().int().nonnegative(),height:z.number().int().nonnegative(),
});
const shapeGroupSchema=z.object({
  placement:z.enum(['inline','anchor']),
  wrap:z.enum(['wrapNone','wrapSquare','wrapTight','wrapThrough','wrapTopAndBottom']).optional(),
  fallback:z.boolean().optional(),truncated:z.boolean().optional(),childSpace:shapeGroupBoundsSchema.optional(),
  members:z.array(z.object({
    kind:z.enum(['group','rectangle','line','textbox','shape','picture','graphic','content']),
    name:z.string().max(163).optional(),text:z.string().max(259).optional(),depth:z.number().int().min(0).max(4),
    bounds:shapeGroupBoundsSchema.optional(),childSpace:shapeGroupBoundsSchema.optional(),
  })).max(32),
});
const shapeAnchorOffsetSchema=z.object({
  horizontalEmu:z.number().int().min(0).max(31_750_000),verticalEmu:z.number().int().min(0).max(635_000),
});
const importedShapeSchema=z.object({
  kind:z.enum(['shape','line','rectangle','textbox']),name:z.string().max(163).optional(),
  widthEmu:z.number().int().min(1).max(18_288_000).optional(),heightEmu:z.number().int().min(1).max(18_288_000).optional(),
  stroke:z.string().regex(/^[0-9a-f]{6}$/i).optional(),fallback:z.boolean().optional(),
  anchor:z.object({
    horizontalFrom:z.string().max(43).optional(),verticalFrom:z.string().max(43).optional(),
    horizontal:z.string().max(43).optional(),vertical:z.string().max(43).optional(),
    wrap:z.enum(['wrapNone','wrapSquare','wrapTight','wrapThrough','wrapTopAndBottom']).optional(),
    offset:shapeAnchorOffsetSchema.optional(),limit:shapeAnchorOffsetSchema.optional(),
  }).optional(),
});
const smartArtSchema = z.object({
  items: z.array(z.string().max(259)).min(1).max(32),
  parents: z.array(z.number().int().min(-1).max(30)).max(32).optional(),
  labelLimit: z.number().int().positive().optional(),
  editableItems: z.array(z.number().int().min(1).max(32)).max(32).optional(),
  processEdit: z.object({append:z.boolean(),deleteLast:z.boolean(),moveStep:z.boolean().optional()}).optional(),
  truncated: z.boolean().optional(),
}).refine(diagram => !diagram.parents || (
  diagram.parents.length === diagram.items.length && diagram.parents.every((parent, index) => parent < index)
));

const revisionReadOnlyReasonSchema = z.enum(['linked_move','unsupported_structure','protected_context']);
const runSchema = z.object({
  proofingLanguage:proofingLanguageSchema,eastAsiaProofingLanguage:proofingLanguageSchema,
  object:z.object({kind:z.enum(['math','control','embedded','textbox','shape','chart','smartart','drawing','footnote','endnote','tracked_insert','tracked_delete','tracked_move_from','tracked_move_to','tracked_format','toc','figure_list','table_list','date_field']),text:z.string().max(1027).optional(),author:z.string().max(163).optional(),date:z.string().max(30).optional(),revisionReadOnlyReason:revisionReadOnlyReasonSchema.optional(),label:z.string().max(163).optional(),editable:z.boolean(),deleteEditable:z.boolean().optional(),unwrapEditable:z.boolean().optional(),controlLock:z.enum(['sdtLocked','contentLocked','sdtContentLocked']).optional(),boundControl:z.boolean().optional(),checkbox:z.boolean().optional(),repeatSection:z.object({items:z.array(z.string().max(1027)).max(32),editable:z.boolean(),structuralEditable:z.boolean(),truncated:z.boolean().optional()}).optional(),dateControl:z.object({value:z.string().regex(/^\d{4}-\d{2}-\d{2}$/),format:controlDateFormatSchema}).optional(),choiceControl:z.object({value:z.string().min(1).max(256),options:z.array(z.string().min(1).max(256)).min(2).max(32)}).optional(),moveDisplayMathUp:z.boolean().optional(),moveDisplayMathDown:z.boolean().optional(),moveShapeUp:z.boolean().optional(),moveShapeDown:z.boolean().optional(),moveSmartArtUp:z.boolean().optional(),moveSmartArtDown:z.boolean().optional(),moveChartUp:z.boolean().optional(),moveChartDown:z.boolean().optional(),fraction:fractionSchema.optional(),matrix:matrixSchema.optional(),squareRoot:z.string().max(1024).optional(),nestedMath:nestedMathSchema.optional(),embedded:z.object({kind:z.enum(['package','link','ole']),program:z.string().max(123).optional(),name:z.string().max(128).optional(),format:z.enum(['docx','xlsx','pptx']).optional(),raster:z.boolean().optional(),replaceable:z.boolean().optional()}).optional(),smartArt:smartArtSchema.optional(),smartArtFrame:chartFrameSchema.optional(),textBoxSize:z.object({widthEmu:z.number().int().min(12700).max(18288000),heightEmu:z.number().int().min(12700).max(18288000)}).optional(),chartFrame:chartFrameSchema.optional(),chartValueReadOnlyReason:z.literal('internalSeriesReferences').optional(),chartSeries:chartSeriesSchema.optional(),chartCachedSeries:chartSeriesSchema.optional(),chartValues:z.array(z.string().min(1).max(64)).min(1).max(32).optional(),rectangle:rectangleSchema.optional(),line:lineSchema.optional(),shapeGroup:shapeGroupSchema.optional(),importedShape:importedShapeSchema.optional(),rectangleResizeEditable:z.boolean().optional()}).optional(),
  link:z.union([z.object({url:z.string().max(2048).regex(/^https?:\/\/\S+$/),bookmark:z.undefined().optional()}),
    z.object({bookmark:bookmarkName,url:z.undefined().optional(),field:z.literal(true).optional(),pageReference:z.literal(true).optional(),plainReference:z.literal(true).optional(),bookmarkEditable:z.boolean().optional(),refreshNeeded:z.boolean().optional(),missingTarget:z.literal(true).optional()})]).optional(),
  picture:z.object({widthEmu:z.number().int().min(1).max(18288000),heightEmu:z.number().int().min(1).max(18288000),alt:z.string().max(1024),preview:z.boolean(),placement:picturePlacementSchema.optional(),horizontalOffsetEmu:z.number().int().min(0).max(31_750_000).optional(),offsetLimitEmu:z.number().int().min(0).max(31_750_000).optional(),verticalOffsetEmu:z.number().int().min(0).max(635_000).optional(),verticalOffsetLimitEmu:z.number().int().min(0).max(635_000).optional(),squareWrap:z.boolean().optional(),importedAnchor:z.boolean().optional(),restoreInline:z.boolean().optional(),align:pictureAlignmentSchema.optional(),rotation:pictureRotationSchema.optional(),rotationEditable:z.boolean().optional(),caption:z.string().max(1024).optional(),captionEditable:z.boolean().optional(),deleteProtected:z.boolean().optional(),captionReference:z.boolean().optional(),moveCaptionUp:z.boolean().optional(),moveCaptionDown:z.boolean().optional(),moveCaptionPreviousCell:z.boolean().optional(),moveCaptionNextCell:z.boolean().optional(),cropEditable:z.boolean().optional(),crop:cropSchema.optional()}).optional(),
  characterStyleId:z.string().max(120).optional(),baseStyle:baseStyleSchema.optional(),underline:z.boolean().optional(),strike:z.boolean().optional(),highlight:z.string().max(40).optional(),vertical:z.string().max(20).optional(),
  splitNoteParagraph:z.boolean().optional(),splitSectionParagraph:z.boolean().optional(),mergeSectionParagraph:z.boolean().optional(),splitLayoutParagraph:z.boolean().optional(),breakTrackable:z.boolean().optional(),
  id: z.string(), text: z.string(), editable: z.boolean(), trackable:z.boolean().optional(), boldTrackable:z.boolean().optional(), bold: z.boolean(), italic: z.boolean(), paragraphStyleOnly:z.boolean().optional(),
  eastAsiaFont: z.string().max(120).regex(/^[^"\\\u0000-\u001f\u007f]+$/u).optional(),
  sizeHalfPoints: z.number().int().min(8).max(288).optional(),
  color: z.string().regex(/^#[0-9a-f]{6}$/i).optional(),
  font: z.string().max(120).regex(/^[^"\\\u0000-\u001f\u007f]+$/u).optional(),
});
const spacing = z.number().int().min(0).max(2880).optional();
const paragraphListSchema=z.object({id:z.number().int().min(0).max(2147483647).optional(),key:z.string().regex(/^[a-zA-Z][a-zA-Z0-9_-]{0,63}$/).optional(),level:z.number().int().min(0).max(8).optional()});
const listIndentSchema=z.object({left:z.number().int().min(-14400).max(14400).optional(),hanging:z.number().int().min(0).max(14400).optional(),firstLine:z.number().int().min(0).max(14400).optional(),unsupported:z.boolean().optional()});
const listLevelLayoutSchema=z.object({left:z.number().int().min(0).max(14400),hanging:z.number().int().min(0).max(14400),align:z.enum(['left','right','center']),suffix:z.enum(['tab','space','nothing']),tab:z.number().int().min(0).max(28800).optional()});
export type ListLevelLayout=z.infer<typeof listLevelLayoutSchema>;
export const listTemplateSchema=z.union([
  z.object({kind:z.literal('bullet'),start:z.literal(1),compound:z.literal(false).optional()}).strict(),
  z.object({kind:z.enum(['decimal','upperRoman','lowerRoman','upperLetter','lowerLetter']),start:z.number().int().min(1),compound:z.boolean().optional()}).strict()
    .refine(template=>template.start <= (template.kind==='decimal'?9999:template.kind.endsWith('Roman')?3999:702)),
]);
export type ListTemplate=z.infer<typeof listTemplateSchema>;
const listInfoSchema=z.object({id:z.number().int().positive().max(2147483647),template:listTemplateSchema.optional(),levels:z.array(z.object({level:z.number().int().min(0).max(8),kind:z.string(),text:z.string(),start:z.number().int().nonnegative(),legal:z.boolean().optional(),restart:z.number().int().min(0).max(7).optional(),layout:listLevelLayoutSchema.optional()})).max(9)});
const tabStopSchema=z.object({position:z.number().int().min(0).max(28800),align:z.enum(['left','center','right','decimal','bar','clear']),leader:z.enum(['none','dot','hyphen','underscore','heavy','middleDot']).optional()});
export type TabStop=z.infer<typeof tabStopSchema>;
const paragraphAlignmentSchema=z.enum(['start','center','end','justify']);
const paragraphFormatSchema = z.object({tabs:z.array(tabStopSchema).max(32).optional(),list:paragraphListSchema.optional(),styleId:z.string().max(120).optional(),
 align:paragraphAlignmentSchema.optional(),before:spacing,after:spacing,
 left:z.number().int().min(-14400).max(14400).optional(),right:z.number().int().min(-14400).max(14400).optional(),firstLine:z.number().int().min(0).max(14400).optional(),hanging:z.number().int().min(0).max(14400).optional(),
 line:z.number().int().min(20).max(2880).optional(),lineRule:z.enum(['auto','exact','atLeast']).optional(),bidi:z.boolean().optional(),textDirection:z.string().max(20).optional(),
});
const outlineLevel=z.number().int().min(0).max(9).optional();
const paragraphSchema = z.object({
  checkboxInsertable: z.boolean().optional(),
  smartArtInsertable: z.boolean().optional(),
  repeatSectionInsertable: z.boolean().optional(),
  compoundRestart:z.object({parentNumber:z.number().int().min(1).max(9999),terminal:z.boolean().optional()}).optional(),
  alignmentTrackable:z.boolean().optional(),mergeTrackable:z.boolean().optional(),
  breakRevision:z.object({kind:z.enum(['tracked_insert','tracked_delete']),text:z.string().max(1027).optional(),
    author:z.string().max(163).optional(),date:z.string().max(30).optional(),revisionReadOnlyReason:revisionReadOnlyReasonSchema.optional(),label:z.string().max(163),editable:z.boolean()}).optional(),
  alignmentRevision:z.object({kind:z.literal('tracked_format'),text:z.string().max(1027).optional(),
    author:z.string().max(163).optional(),date:z.string().max(30).optional(),revisionReadOnlyReason:revisionReadOnlyReasonSchema.optional(),label:z.string().max(163),editable:z.boolean()}).optional(),
  list:paragraphListSchema.optional(),listLabel:z.string().max(240).optional(),inheritedListIndent:listIndentSchema.optional(),directListIndent:listIndentSchema.optional(),
  anchor:z.string().regex(/^[0-7][0-9A-F]{7}$/).optional(),
  outlineLevel,outlineOverride:outlineLevel,
  sectionId:z.string().optional(),styleId:z.string().max(120).optional(),id: z.string(), runs: z.array(runSchema), structureEditable: z.boolean().optional(),
  pageBreakBefore: z.boolean().optional(), pageBreakAfter: z.boolean().optional(), columnBreakAfter: z.boolean().optional(),
  moveNoteUp:z.boolean().optional(),moveNoteDown:z.boolean().optional(),
  moveCommentUp:z.boolean().optional(),moveCommentDown:z.boolean().optional(),
  moveHyperlinkUp:z.boolean().optional(),moveHyperlinkDown:z.boolean().optional(),
  moveBookmarkUp:z.boolean().optional(),moveBookmarkDown:z.boolean().optional(),
  layout: paragraphFormatSchema.optional(),
});
const paperSize = z.number().int().min(2000).max(50000);
const paperMargin = z.number().int().min(0).max(50000);
export const maxHeaderFooterDistance = 31680;
export const maxSectionGutter = 31680;
const sectionGutter = z.number().int().min(0).max(maxSectionGutter).optional();
const headerFooterDistance = z.number().int().min(0).max(maxHeaderFooterDistance).optional();
const pageSchema = z.object({
  width: paperSize, height: paperSize,
  top: paperMargin, right: paperMargin, bottom: paperMargin, left: paperMargin,
}).refine(page => page.left + page.right <= page.width - 1200 && page.top + page.bottom <= page.height - 1200);
const headerFooterUpdateSchema=z.object({kind:z.enum(['header','footer']),variant:z.enum(['default','first','even']),linkPrevious:z.boolean().optional(),pageNumber:z.boolean().optional(),totalPages:z.boolean().optional(),compactPageNumbers:z.boolean().optional(),text:z.string().max(65536).optional()});
const headerFooterInfoSchema=z.object({kind:z.enum(['header','footer']),variant:z.enum(['default','first','even']),linked:z.boolean(),sourceSectionId:z.string().optional(),pageNumber:z.boolean().optional(),totalPages:z.boolean().optional(),compactPageNumbers:z.boolean().optional(),text:z.string().max(65536),editable:z.boolean(),truncated:z.boolean().optional()});
export type HeaderFooterInfo=z.infer<typeof headerFooterInfoSchema>;
const pageNumberFormatSchema=z.enum(['decimal','upperRoman','lowerRoman','upperLetter','lowerLetter']);
export const sectionFormatSchema=z.object({gutter:sectionGutter,headerDistance:headerFooterDistance,footerDistance:headerFooterDistance,pageNumberStart:z.number().int().min(-1).max(2147483647).optional(),pageNumberFormat:pageNumberFormatSchema.optional(),headerFooters:z.array(headerFooterUpdateSchema).max(6).optional(),firstPage:z.boolean().optional(),width:paperSize.optional(),height:paperSize.optional(),top:paperMargin.optional(),right:paperMargin.optional(),bottom:paperMargin.optional(),left:paperMargin.optional(),orientation:z.enum(['portrait','landscape']).optional(),columns:z.number().int().min(1).max(12).optional(),columnSpace:z.number().int().min(0).max(14400).optional(),columnSeparator:z.boolean().optional(),breakType:z.enum(['nextPage','continuous','evenPage','oddPage','nextColumn']).optional()});
const sectionSchema=z.object({gutter:sectionGutter,gutterAtTop:z.boolean().optional(),headerDistance:headerFooterDistance,footerDistance:headerFooterDistance,pageNumberStart:z.number().int().min(0).max(2147483647).optional(),pageNumberFormat:z.string().optional(),headerFooters:z.array(headerFooterInfoSchema).max(6).optional(),firstPage:z.boolean().optional(),id:z.string(),startBlock:z.number().int().nonnegative(),endBlock:z.number().int().min(-1),page:pageSchema,orientation:z.enum(['portrait','landscape']),columns:z.number().int().min(1).max(12),columnSpace:z.number().int().min(0).max(14400),columnSeparator:z.boolean().optional(),columnRuleEditable:z.boolean().optional(),breakType:z.string().max(40),editable:z.boolean(),simplePageFlow:z.boolean().optional()});
export type SectionFormat=z.infer<typeof sectionFormatSchema>;
export type SectionInfo=z.infer<typeof sectionSchema>;
export type SectionOperation={type:'update_section';sectionId:string;section:SectionFormat};
const followingStyleSchema=z.object({id:z.string().max(120),layout:paragraphFormatSchema.optional(),outlineLevel,run:runSchema});
const styleInfoSchema=z.object({outlineLevel,id:z.string().max(120),name:z.string().max(256),kind:z.enum(['paragraph','character']),basedOn:z.string().optional(),nextStyleId:z.string().max(120).optional(),nextStyleProtected:z.boolean().optional(),editable:z.boolean(),run:baseStyleSchema.extend({reset:z.boolean().optional()}).optional(),paragraph:paragraphFormatSchema.optional(),following:followingStyleSchema.optional()});
export const snapshotSchema = z.object({
  protection:z.enum(['readOnly','comments','trackedChanges','forms']).optional(),
  lists:z.array(listInfoSchema).max(500).optional(),
  trackedChanges:z.boolean().optional(),
  comments:z.array(z.object({id:z.string(),author:z.string(),date:z.string().optional(),text:z.string(),paragraphId:z.string().optional(),locationUnavailable:z.enum(['missing_reference','ambiguous_markers','unsupported_story','invalid_range']).optional(),parentId:z.string().optional(),resolved:z.boolean().optional(),resolutionEditable:z.boolean().optional()})).max(100).optional(),
  bookmarks:z.array(z.object({figure:z.boolean().optional(),table:z.boolean().optional(),name:bookmarkName,paragraphId:z.string(),renameEditable:z.boolean().optional(),textReference:z.boolean().optional(),pageReference:z.boolean().optional(),numberReference:z.boolean().optional()})).max(500).optional(),
  evenAndOddHeaders: z.boolean().optional(),
  defaultTabStop: z.number().int().min(1).max(32767).optional(),
 sections:z.array(sectionSchema).max(128).optional(),
  styles:z.array(styleInfoSchema).max(500).optional(),id: z.string(), name: z.string(), revision: z.number().int().nonnegative(),
  sequence: z.number().int().nonnegative(), page: pageSchema.optional(), warnings: z.array(z.string()),
  history: z.object({ undo: z.number().int().min(0).max(10), redo: z.number().int().min(0).max(10), undoActor: z.enum(['human', 'ai']).optional(), redoActor: z.enum(['human', 'ai']).optional() }).optional(),
  blocks: z.array(z.discriminatedUnion('type', [
    z.object({ id: z.string(), type: z.literal('paragraph'), paragraph: paragraphSchema }),
    z.object({ id: z.string(), type: z.literal('table'), tableEditable: z.boolean().optional(), tableFigureOrderProtected:z.boolean().optional(), tableCaptionInsertable:z.boolean().optional(), tableCaptionReference:z.string().optional(), tableCaptionReferenceProtected:z.boolean().optional(), prependParagraph:z.boolean().optional(), rows: z.array(z.object({
      height: z.number().int().min(1).max(31680).optional(),
      cells: z.array(z.object({ id: z.string(), paragraphs: z.array(paragraphSchema) })),
    })) }),
  ])),
});
export const eventSchema = z.object({
  historyDirection: z.enum(['undo', 'redo']).optional(),
  textOnly:z.boolean().optional(),
  sequence: z.number().int().nonnegative(), revision: z.number().int().nonnegative(),
  type: z.enum(['docx.committed', 'docx.reload']), actor: z.string().optional(),
});
export type DocumentEvent = z.infer<typeof eventSchema>;
export type Snapshot = z.infer<typeof snapshotSchema>;
export type TableBlock = Extract<Snapshot['blocks'][number],{type:'table'}>;
export type Paragraph = z.infer<typeof paragraphSchema> & {draftListLayout?: ListLevelLayout};
export type Run = z.infer<typeof runSchema>;
export type TextOperation = {
  type: 'replace_run_text' | 'replace_cell_text'; targetId: string; expectedText: string; text: string;
};

export type StyleInfo=z.infer<typeof styleInfoSchema>;
export type StyleParagraphProperty = 'align'|'bidi'|'textDirection'|'left'|'right'|'firstLine'|'before'|'after'|'line';
export type StyleDefinition={id:string;name?:string;kind:'paragraph'|'character';basedOn?:string;nextStyleId?:string;run?:InlineStyle;paragraph?:ParagraphFormat;clearParagraph?:StyleParagraphProperty[]};
export type InlineStyle = {proofingLanguage?:string; eastAsiaProofingLanguage?:string; styleId?:string; reset?: boolean; underline?: boolean; strike?: boolean; highlight?: string; vertical?: string; bold?: boolean; italic?: boolean; color?: string; font?: string; latinFont?: string; eastAsiaFont?: string; sizeHalfPoints?: number };
export type ParagraphFormat = z.infer<typeof paragraphFormatSchema>;
export type ParagraphOperation = {
 type: 'replace_paragraphs'; targetId: string; endTargetId: string; expectedText: string; text: '';
 paragraphs: Array<{ sourceId: string; newIdentity?: true; styleDefaults?: true; format?: ParagraphFormat; runs: Array<{ sourceId: string; text: string; useParagraphDefaults?: true; style?: InlineStyle }> }>;
};
export type StyleOperation={type:'define_style';styleDefinition:StyleDefinition};
export type ListSetup =
  | {kind:'bullet';start?:number}
  | {kind:'decimal'|'upperRoman'|'lowerRoman'|'upperLetter'|'lowerLetter';start?:number;compound?:boolean}
  | {sourceId:number;level?:number;start:number};
export type ListDefinition=ListSetup & {key:string};
export type ListOperation={type:'define_list';listDefinition:ListDefinition};
export type CompoundListRestartOperation={type:'restart_compound_sublevel';targetId:string;endTargetId:string;listStart:number};
export type ParagraphList=z.infer<typeof paragraphListSchema>;
export type TableAction = 'insert' | 'delete' | 'add_row' | 'delete_row' | 'move_row' | 'add_column' | 'delete_column' | 'move_column' | 'set_row_height';
export type TableEdit = {action:'insert_body_paragraph_before'} | {action:'insert_caption';caption:string} | {action:TableAction;rows?:number;columns?:number;index?:number;destination?:number;height?:number};
export type TableOperation = {type:'update_table';targetId:string;table:TableEdit};
export type BoundaryMode = 'page_before' | 'no_page_before' | 'no_page_after' | 'column_after' | 'no_column_after' | 'section_next_page' | 'section_next_column' | 'section_continuous' | 'section_even_page' | 'section_odd_page' | 'remove_section' | 'move_section_earlier' | 'move_section_later';
export type BoundaryOperation = {type:'update_boundary'; targetId:string; boundary:BoundaryMode};
export type ImageOperation = {type:'update_image';targetId:string;image:{action:'insert';base64:string;alt?:string;widthEmu?:number}|{action:'set_alt';alt:string}|{action:'delete'}|{action:'resize';widthEmu:number}|{action:'replace';base64:string}|{action:'crop';crop:z.infer<typeof cropSchema>}|{action:'rotate';rotation:z.infer<typeof pictureRotationSchema>}|{action:'align';align:z.infer<typeof pictureAlignmentSchema>}|{action:'set_placement';placement:Exclude<z.infer<typeof picturePlacementSchema>,'floating_offset'>}|{action:'set_placement';placement:'floating_offset';horizontalOffsetEmu:number;verticalOffsetEmu?:number}} | {type:'insert_picture_caption';targetId:string;expectedText:'';text:string} | {type:'edit_picture_caption';targetId:string;expectedText:string;text:string} | {type:'move_picture_caption_up';targetId:string} | {type:'move_picture_caption_down';targetId:string} | {type:'move_picture_caption_previous_cell';targetId:string} | {type:'move_picture_caption_next_cell';targetId:string};
export type ReferenceEdit = {action:'insert_date_field';dateFormat?:ControlDateFormat} | {action:'insert_figure_ref';figureId:string} | {action:'insert_table_ref';tableId:string} | {action:'insert_toc'|'update_toc'|'refresh_date_field'|'refresh_bookmark_ref'|'insert_figure_list'|'insert_table_list'|'update_caption_list'} | {action:'insert_bookmark'|'insert_bookmark_ref'|'insert_bookmark_page_ref'|'insert_bookmark_number_ref';bookmark:string} | {action:'rename_bookmark';bookmark:string;newBookmark:string} | {action:'delete_bookmark';bookmark:string} | {action:'insert_footnote'|'insert_endnote'|'set_footnote_text'|'set_endnote_text';text:string} | {action:'delete_footnote'|'delete_endnote'} |
  {action:'insert_link';text:string;url:string} | {action:'insert_link';text:string;bookmark:string} | {action:'set_link_url';url:string} | {action:'set_link_bookmark';bookmark:string} | {action:'unlink'};
export type ReferenceOperation = {type:'update_reference';targetId:string;reference:ReferenceEdit};
export type CommentRange = {startRunId:string;endRunId:string;startOffset:number;endOffset:number};
export type CommentOperation = {type:'add_comment';targetId:string;comment:{text:string} & Partial<CommentRange>} | {type:'reply_comment';targetId:string;comment:{text:string}} | {type:'resolve_comment';targetId:string}|{type:'reopen_comment';targetId:string};
export type MathOperation = {type:'update_math';targetId:string;math:{action:'insert'|'replace'|'delete'|'insert_root'|'replace_root';expression?:string}|{action:'insert_fraction'|'replace_fraction';fraction:z.infer<typeof fractionSchema>}|
  {action:'insert_matrix';matrix:MathMatrix}|{action:'edit_matrix_cell';matrixCell:{row:number;column:number;expectedText:string;text:string}}|
  {action:'edit_matrix_axis';matrixAxis:{axis:'row'|'column';mode:'insert'|'delete';index:number;values:string[]}}|
  {action:'move_display_up'|'move_display_down'}|{action:'insert_nested';nested:z.infer<typeof nestedMathSchema>}|{action:'edit_nested_leaf';nestedLeaf:{leaf:'numerator'|'denominator';expectedText:string;text:string}}};
export type ParagraphMoveOperation = {type:'move_bookmark_up';targetId:string} | {type:'move_bookmark_down';targetId:string} |
  {type:'move_hyperlink_up';targetId:string} | {type:'move_hyperlink_down';targetId:string} |
  {type:'move_note_up';targetId:string} | {type:'move_note_down';targetId:string} |
  {type:'move_comment_up';targetId:string} | {type:'move_comment_down';targetId:string};
export type RevisionReviewOperation = {type:'accept_revision';targetId:string}|{type:'reject_revision';targetId:string};
export type TrackTextOperation = {type:'track_run_text';targetId:string;expectedText:string;text:string} |
  {type:'track_run_bold';targetId:string;expectedText:string;bold:boolean} |
  {type:'track_run_format';targetId:string;expectedText:string;trackedRunFormat:Partial<Record<'italic'|'underline'|'strike',boolean>>} |
  {type:'track_paragraph_break';targetId:string;expectedText:string;text:string} |
  {type:'track_paragraph_merge';targetId:string} |
  {type:'track_paragraph_alignment';targetId:string;alignment:z.infer<typeof paragraphAlignmentSchema>};
export type ChartKind='pie'|'bar'|'line';
export type RepeatSectionInsertOperation = {
  type:'insert_repeat_section';targetId:string;repeatSectionInsert:{title:string;items:string[]};
};
export type RepeatSectionOperation = {
  type:'edit_repeat_section';targetId:string;expectedText:string;text:string;
  repeatSection:{action:'update_text'|'duplicate'|'delete';index:number};
};
export type ObjectTextOperation = {
  type:'insert_control_checkbox';targetId:string;checkbox:{checked:boolean;label?:string};
} | {
  type:'update_control_checkbox';targetId:string;checkbox:{checked:boolean;expected:boolean};
} | {
  type:'delete_smartart';targetId:string;
} | {
  type:'resize_smartart';targetId:string;smartArtWidthEmu:number;
} | {
  type:'move_smartart_up';targetId:string;
} | {
  type:'move_smartart_down';targetId:string;
} | {
  type:'insert_smartart';targetId:string;smartArtInsert:{labels:string[]};
} | {
  type:'update_smartart_structure';targetId:string;smartArtStructure:
    {action:'append'|'delete_last';expectedLast:string;label?:string} |
    {action:'move_step';expectedLast:string;step:number;destination:number;expectedStep:string;expectedDestination:string};
} | {type:'update_smartart_text';targetId:string;smartArtItem:number;expectedText:string;text:string} | {type:'insert_control_date';targetId:string;expectedText:string;text:string;controlDateFormat?:ControlDateFormat} | {type:'insert_control_text'|'update_control_text'|'update_control_date'|'update_control_choice'|'update_textbox_text'|'insert_textbox'|'update_chart_title';targetId:string;expectedText:string;text:string} | {type:'resize_chart';targetId:string;chartWidthEmu:number} |
  {type:'resize_textbox';targetId:string;textBoxSize:{widthEmu:number;heightEmu:number}} |
  {type:'delete_textbox';targetId:string} |
  {type:'insert_control_choice';targetId:string;expectedText:'';text:string;choiceOptions:{label:string;value:string}[]} |
  {type:'update_chart_value';targetId:string;chartValue:{series?:number;point:number;expectedValue:string;value:string}} |
  {type:'unwrap_control';targetId:string} |
  {type:'delete_chart';targetId:string} | {type:'move_chart_up';targetId:string} | {type:'move_chart_down';targetId:string} |
  {type:'insert_chart';targetId:string;chartInsert:{kind?:ChartKind;title:string;points:{label:string;value:string}[]}};
export type ShapeOperation = {type:'insert_line';targetId:string;lineSize:{widthEmu:number;heightEmu:number}} |
  {type:'resize_line';targetId:string;lineSize:{widthEmu:number;heightEmu:number}} |
  {type:'update_shape_anchor';targetId:string;shapeAnchor:z.infer<typeof shapeAnchorOffsetSchema>} |
  {type:'delete_line';targetId:string} | {type:'move_shape_up';targetId:string} | {type:'move_shape_down';targetId:string} |
  {type:'insert_rectangle';targetId:string} | {type:'delete_rectangle';targetId:string} |
  {type:'update_rectangle_colors';targetId:string;rectangleColors:{fill:string;stroke:string}} |
  {type:'resize_rectangle';targetId:string;rectangleSize:{widthEmu:number;heightEmu:number}};
export type ProtectedParagraphSplit = {type:'split_note_paragraph'|'split_section_paragraph'|'split_layout_paragraph';targetId:string;expectedText:string;text:string};
export type ProtectedParagraphMerge = {type:'merge_section_paragraph';targetId:string;expectedText:string;text:''};
export type DefaultTabStopOperation = { type: 'update_default_tab_stop'; defaultTabStop: number };
export type EmbeddedPackageOperation = {type:'update_embedded_package';targetId:string;embeddedBase64:string};
export type Operation = RepeatSectionInsertOperation | RepeatSectionOperation | EmbeddedPackageOperation | DefaultTabStopOperation | CompoundListRestartOperation | ProtectedParagraphSplit | ProtectedParagraphMerge | TrackTextOperation | ObjectTextOperation | RevisionReviewOperation | ParagraphMoveOperation | TextOperation | ParagraphOperation | StyleOperation | SectionOperation | { type: 'update_header_parity'; evenAndOddHeaders: boolean } | BoundaryOperation | ImageOperation | ReferenceOperation | CommentOperation | MathOperation | ListOperation | TableOperation | ShapeOperation;
export type DraftFocus = { runId: string; start: number; end: number; selection?: import('./selection').TextSelection };
export type StructureAction = 'split' | 'mergeBackward' | 'mergeForward' | 'moveUp' | 'moveDown';
