import { expect,it } from 'vitest';
import { compareParagraphs, resolveParagraphChange, restoreAnchoredPoint } from '../src/docx/paragraphs';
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
