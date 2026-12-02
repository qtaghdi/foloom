import { expect,it } from 'vitest';
import { compareParagraphs, compareParagraphStructure, resolveParagraphChange, restoreAnchoredPoint, restoreSplitSelection } from '../src/docx/paragraphs';
import type { Snapshot } from '../src/docx/contracts';
import { createDocumentView } from '../src/docx/view';

function block(id:string,text:string,anchor?:string):Snapshot['blocks'][number]{
  return {type:'paragraph',id,paragraph:{id,anchor,structureEditable:true,runs:[{id:id+'-r',text,editable:true,bold:false,italic:false}]}};
}
const original:Snapshot={id:'document',name:'docx',revision:1,sequence:0,warnings:[],
  blocks:[block('a','same','00000001'),block('b','original','00000002'),block('plain','ambiguous')]};

it('follows native anchors through moved and inserted blocks without guessing other targets',()=>{
  const next={...original,revision:2,blocks:[
    block('new','inserted'),block('b2','updated','00000002'),block('plain2','not a reliable match'),block('a2','same','00000001'),
  ]};
  expect(compareParagraphs(original,next)).toEqual([{
    key:'1',anchor:'00000002',label:'본문 문단 2',before:'original',after:'updated',resultText:'updated',
  }]);
  expect(compareParagraphs(original,{...next,revision:3})).toEqual([]);
});
it('uses positions only for a server-declared text-only commit',()=>{
  const next={...original,revision:2,blocks:[...original.blocks.slice(0,2),block('plain2','text edit')]};
  expect(compareParagraphs(original,next)).toEqual([]);
  expect(compareParagraphs(original,next,true)).toMatchObject([{key:'2',before:'ambiguous',after:'text edit'}]);
});

it('restores a point in the same paragraph after history changes its position',()=>{
  const next={...original,revision:2,blocks:[block('b2','short','00000002'),block('a2','same','00000001')]};
  expect(restoreAnchoredPoint(original,next,{runId:'b-r',offset:7})).toEqual({runId:'b2-r',offset:5});
  expect(restoreAnchoredPoint(original,{...next,blocks:next.blocks.slice(1)},{runId:'b-r',offset:3})).toBeNull();
  expect(restoreAnchoredPoint(original,next,{runId:'plain-r',offset:0})).toBeUndefined();
});

it('maps a stable anchor to editable text even if paragraph structure is protected', () => {
  const block = original.blocks[1]!;
  if (block.type !== 'paragraph') throw new Error('expected a paragraph fixture');
  const after: Snapshot = {...original, blocks: [
    {...block, paragraph:{...block.paragraph, structureEditable:false, runs:[
      {...block.paragraph.runs[0]!, id:'b2-r'},
    ]}},
  ]};
  expect(restoreAnchoredPoint(original, after, {runId:'b-r', offset:2})).toEqual({runId:'b2-r', offset:2});
});

it('keeps both sides of a native run boundary and logical UTF-16 positions after reformatting', () => {
  const withRuns=(parts:string[]):Snapshot=>{
    const value=block('paragraph','','00000003');
    if(value.type!=='paragraph')throw new Error('expected paragraph fixture');
    return {...original,blocks:[{...value,paragraph:{...value.paragraph,runs:parts.map((text,i)=>({
      id:'r'+i,text,editable:true,bold:false,italic:false,
    }))}}]};
  };
  const before=withRuns(['A😀','BC','D']);
  const after=withRuns(['A','😀','BC','D']);
  expect(restoreAnchoredPoint(before,after,{runId:'r1',offset:1},true)).toEqual({runId:'r2',offset:1});
  expect(restoreAnchoredPoint(before,withRuns(['A','x','BD']),{runId:'r1',offset:1},true)).toBeNull();
  expect(restoreAnchoredPoint(before,after,{runId:'r0',offset:3})).toEqual({runId:'r1',offset:2});
  expect(restoreAnchoredPoint(before,after,{runId:'r1',offset:0})).toEqual({runId:'r2',offset:0});
  expect(restoreAnchoredPoint(after,withRuns(['A😀BC','D']),{runId:'r2',offset:1})).toEqual({runId:'r0',offset:4});
});

it('keeps the two ends of a backward selection through a committed split Undo and Redo', () => {
  const joined = {...original, revision:1, blocks:[block('joined','A😀BC한글','00000004'), original.blocks[0]!]};
  const split = {...original, revision:2, blocks:[block('left','A😀','00000004'), block('right','BC한글','00000005'), original.blocks[0]!]};
  const selection = {anchor:{runId:'right-r',offset:3},focus:{runId:'left-r',offset:1}};
  const undone = {...joined, revision:3};
  const recovered = restoreSplitSelection(split, undone, selection);
  expect(recovered).toEqual({anchor:{runId:'joined-r',offset:6},focus:{runId:'joined-r',offset:1}});
  expect(restoreSplitSelection(undone,{...split,revision:4},recovered!)).toEqual(selection);
  const joinPoint = {runId:'joined-r',offset:3};
  const rightStart = {runId:'right-r',offset:0};
  expect(restoreSplitSelection(undone,{...split,revision:4},{anchor:joinPoint,focus:joinPoint}))
    .toEqual({anchor:rightStart,focus:rightStart});
});

it('uses the unique newly assigned anchor even for an imported left paragraph without an ID', () => {
  const joined = {...original, revision:3, blocks:[block('joined','left right'), ...original.blocks]};
  const split = {...original, revision:4, blocks:[block('left','left '), block('right','right','00000005'), ...original.blocks]};
  const a = {runId:'joined-r',offset:8};
  const b = {runId:'a-r',offset:2};
  expect(restoreSplitSelection(joined,split,{anchor:a,focus:b})).toEqual({anchor:{runId:'right-r',offset:3},focus:b});
  const unexpected = {...split, blocks:[...split.blocks.slice(0,2),block('a','changed','00000001'),...split.blocks.slice(3)]};
  expect(restoreSplitSelection(joined,unexpected,{anchor:a,focus:b})).toBeUndefined();
  const duplicate = {...split, blocks:[...split.blocks.slice(0,2),block('a','same','00000005'),...split.blocks.slice(3)]};
  expect(restoreSplitSelection(joined,duplicate,{anchor:a,focus:b})).toBeUndefined();
  const otherDocument = {...split, id:'different'};
  expect(restoreSplitSelection(joined,otherDocument,{anchor:a,focus:b})).toBeUndefined();
});

it('restores a reverse selection through multiple committed splits at separate positions', () => {
  const joined = {...original, blocks:[
    block('first','A😀BC한글'), block('divider','Unchanged','00000002'), block('last','End again','00000003'),
  ]};
  const split = {...joined, revision:2, blocks:[
    block('left','A😀'), block('middle','BC','00000004'), block('right','한글','00000005'),
    joined.blocks[1]!, block('secondLeft','End ','00000003'), block('secondRight','again','00000006'),
  ]};
  const backward = {anchor:{runId:'secondRight-r',offset:2},focus:{runId:'right-r',offset:1}};
  const undo = {anchor:{runId:'last-r',offset:6},focus:{runId:'first-r',offset:6}};
  const undone = {...joined, revision:3};
  expect(restoreSplitSelection(split,undone,backward)).toEqual(undo);
  expect(restoreSplitSelection(undone,{...split,revision:4},undo)).toEqual(backward);
  expect(restoreSplitSelection(split,{...undone,revision:4},backward)).toBeUndefined();

  const wrongText = {...split, blocks:[...split.blocks.slice(0,2),block('changed','한말','00000005'),...split.blocks.slice(3)]};
  expect(restoreSplitSelection(wrongText,undone,backward)).toBeUndefined();
  const withPageBreak = split.blocks[2]!;
  if (withPageBreak.type !== 'paragraph') throw new Error('expected a paragraph fixture');
  const protectedSplit = {...split, blocks:[...split.blocks.slice(0,2),
    {...withPageBreak,paragraph:{...withPageBreak.paragraph,pageBreakBefore:true}}, ...split.blocks.slice(3)]};
  expect(restoreSplitSelection(protectedSplit,undone,backward)).toBeUndefined();
});

it('keeps backward selection across a committed split inside the same table cell', () => {
  const paragraph = (id:string, text:string, anchor?:string) => {
    const entry = block(id,text,anchor);
    if (entry.type !== 'paragraph') throw new Error('expected paragraph fixture');
    return entry.paragraph;
  };
  const neighbor = paragraph('neighbor','Unchanged neighbor','00000008');
  const joinedTable: Snapshot['blocks'][number] = {type:'table',id:'table',rows:[{height:380,cells:[
    {id:'a',paragraphs:[paragraph('joined','A😀BC한글')]}, {id:'b',paragraphs:[neighbor]},
  ]}]};
  const splitTable = {...joinedTable,rows:[{height:380,cells:[
    {id:'a-next',paragraphs:[paragraph('left','A😀'),paragraph('right','BC한글','00000009')]},
    {id:'b-next',paragraphs:[neighbor]},
  ]}]};
  const split = {...original,revision:2,blocks:[original.blocks[0]!,splitTable]};
  const joined = {...split,revision:3,blocks:[original.blocks[0]!,joinedTable]};
  const selected = {anchor:{runId:'right-r',offset:3},focus:{runId:'left-r',offset:1}};
  const recovered = {anchor:{runId:'joined-r',offset:6},focus:{runId:'joined-r',offset:1}};
  expect(restoreSplitSelection(split,joined,selected)).toEqual(recovered);
  expect(restoreSplitSelection(joined,{...split,revision:4},recovered)).toEqual(selected);
  const [a,b] = joinedTable.rows[0]!.cells;
  const rejects = [
    {...joinedTable,rows:[{height:390,cells:[a!,b!]}]},
    {...joinedTable,rows:[{height:380,cells:[b!,a!]}]},
    {...joinedTable,rows:[{height:380,cells:[a!,{id:'b',paragraphs:[paragraph('changed','Unexpected','00000008')]}]}]},
  ];
  for (const table of rejects) {
    expect(restoreSplitSelection(split,{...joined,blocks:[original.blocks[0]!,table]},selected)).toBeUndefined();
  }
});

it('follows intact AI review text through a move and removes the link after a split or merge', () => {
  const after: Snapshot = {...original, revision:2, blocks:[
    original.blocks[0]!, block('b2','Original plus changed tail','00000002'),
  ]};
  const [change] = compareParagraphs(original, after);
  const preview = {...change!, session:after.id, revision:after.revision};
  expect(resolveParagraphChange(after,preview)?.key).toBe('1');
  const moved = {...after, revision:3, blocks:[after.blocks[1]!, after.blocks[0]!]};
  expect(resolveParagraphChange(moved,preview)?.key).toBe('0');

  const split = {...moved, blocks:[
    block('b3','Original plus ','00000002'), block('tail','changed tail','00000004'), moved.blocks[1]!,
  ]};
  expect(resolveParagraphChange(split,preview)).toBeUndefined();
  const merged = {...moved, blocks:[block('b4','Original plus changed tail and another paragraph','00000002')]};
  expect(resolveParagraphChange(merged,preview)).toBeUndefined();
  const deleted = {...moved, blocks:[block('new','Original plus changed tail','00000006')]};
  expect(resolveParagraphChange(deleted,preview)).toBeUndefined();
  const duplicate = {...moved, blocks:[moved.blocks[0]!, moved.blocks[0]!]};
  expect(resolveParagraphChange(duplicate,preview)).toBeUndefined();
});

it('creates AI locations for both sides of a proved split and its subsequent merge', () => {
  const joined = {...original, blocks:[block('joined','A😀BC한글'), block('other','Elsewhere','00000002')]};
  const split = {...joined, revision:2, blocks:[
    block('left','A😀'), block('right','BC한글','00000003'), joined.blocks[1]!,
  ]};
  const changes = compareParagraphStructure(joined, split);
  expect(changes).toMatchObject([
    {structure:'split',key:'0',before:'A😀BC한글',after:'A😀'},
    {structure:'split',key:'1',before:'A😀BC한글',after:'BC한글',anchor:'00000003',resultText:'BC한글'},
  ]);
  const right = {...changes[1]!,session:split.id,revision:split.revision};
  const moved = {...split,revision:3,blocks:[split.blocks[1]!,split.blocks[0]!,split.blocks[2]!]};
  expect(resolveParagraphChange(moved,right)?.key).toBe('0');

  const merged = {...joined,revision:3};
  expect(compareParagraphStructure(split,merged)).toMatchObject([
    {structure:'merge',key:'0',before:'A😀\nBC한글',after:'A😀BC한글'},
  ]);
  expect(resolveParagraphChange(merged,right)).toBeUndefined();

  const concurrentText = {...split,blocks:[
    split.blocks[0]!,block('right','BC 한글','00000003'),split.blocks[2]!,
  ]};
  expect(compareParagraphStructure(joined,concurrentText)).toEqual([]);
  expect(compareParagraphStructure(joined,{...split,revision:3})).toEqual([]);
});

it('limits anchorless and large paragraphs to the revision that contained the change', () => {
  for (const anchor of [undefined,'00000004']) {
    const old = {...original, revision:1, blocks:[block('old','old',anchor)]};
    const next = {...old, revision:2, blocks:[block('new','a'.repeat(8193),anchor)]};
    const [change] = compareParagraphs(old,next,true);
    const preview = {...change!, session:next.id, revision:next.revision};
    expect(preview.resultText).toBeUndefined();
    expect(resolveParagraphChange(next,preview)?.key).toBe('0');
    expect(resolveParagraphChange({...next,revision:3},preview)).toBeUndefined();
  }
});

it('records only activity metadata and expires the separate document preview with the activity entry', () => {
  const { view, activity, paragraphPreviews } = createDocumentView();
  const next = {...original,revision:2,blocks:[original.blocks[0]!,block('edited','Private revision text','00000002')]};
  const [change] = compareParagraphs(original,next);
  view.paragraphChange!({id:'event:1',actor:'ai',state:'committed',title:'Text changed',revision:2},
    {...change!,session:next.id,revision:2});
  expect(activity.entries()[0]).toMatchObject({id:'event:1',revision:2});
  expect(JSON.stringify(activity.entries())).not.toContain('Private revision text');
  expect(paragraphPreviews().get('event:1')?.after).toBe('Private revision text');
  for (let index=2; index<=61; index++) {
    view.activity!({id:`event:${index}`,actor:'human',state:'committed',title:'Saved'});
  }
  expect(paragraphPreviews().has('event:1')).toBe(false);
});
