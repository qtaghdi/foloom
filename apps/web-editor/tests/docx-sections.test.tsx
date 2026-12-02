import { render } from 'solid-js/web';
import { expect,it,vi } from 'vitest';
import { layoutPreviewPages, previewPages } from '../src/docx/document-content';
import { DocumentSectionToolbar } from '../src/docx/document-section-toolbar';
import { previewPageLayout,previewSection,validateSection } from '../src/docx/sections';
import type { SectionInfo, Snapshot } from '../src/docx/contracts';

const section:SectionInfo={id:'s',startBlock:0,endBlock:0,page:{width:11906,height:16838,top:1440,right:1440,bottom:1440,left:1440},orientation:'portrait',columns:1,columnSpace:720,breakType:'nextPage',editable:true};
it('keeps local form changes pending until explicitly applied to the chosen section',async()=>{
 const host=document.createElement('div'),apply=vi.fn(()=>true);document.body.append(host);
 const dispose=render(()=><DocumentSectionToolbar sections={[section]} disabled={false} onApply={apply}/>,host);
 await Promise.resolve();
 const direction=host.querySelector<HTMLSelectElement>('[aria-label="용지 방향"]')!;direction.value='landscape';direction.dispatchEvent(new Event('change',{bubbles:true}));
 expect(apply).not.toHaveBeenCalled();
 [...host.querySelectorAll('button')].find(button=>button.textContent==='선택 구역 적용')!.click();
 expect(apply).toHaveBeenCalledWith('s',expect.objectContaining({width:16838,height:11906,orientation:'landscape'}));dispose();host.remove();
});
it('rejects margins or column gaps that leave no content area',()=>{
 expect(validateSection(previewSection(section,{left:11000}))).not.toBe('');
 expect(validateSection(previewSection(section,{columns:12,columnSpace:14400}))).not.toBe('');
 expect(section.page.left).toBe(1440);
});

it('stages continuation without replacing an imported numbering format',async()=>{
 const host=document.createElement('div'),apply=vi.fn(()=>true);document.body.append(host);
 const existing={...section,pageNumberStart:12,pageNumberFormat:'chicago'};
 const dispose=render(()=><DocumentSectionToolbar sections={[existing]} disabled={false} onApply={apply}/>,host);
 await Promise.resolve();
 const start=host.querySelector<HTMLSelectElement>('[aria-label="쪽 번호 시작 방식"]')!;
 start.value='continue';start.dispatchEvent(new Event('change',{bubbles:true}));
 expect(apply).not.toHaveBeenCalled();
 [...host.querySelectorAll('button')].find(button=>button.textContent==='선택 구역 적용')!.click();
 expect(apply).toHaveBeenCalledWith('s',{pageNumberStart:-1});
 expect(previewSection(existing,{pageNumberStart:-1})).toMatchObject({pageNumberStart:undefined,pageNumberFormat:'chicago'});
 dispose();host.remove();
});


it('inserts only the needed blank page and carries parity into the next ordinary section',()=>{
 const first={...section,id:'a'};
 const second={...section,id:'b',firstPage:true,breakType:'oddPage'};
 const third={...section,id:'c'};
 const blocks:Snapshot['blocks']=['a','b','b','c'].map((sectionId,index)=>({
  id:String(index),type:'paragraph',paragraph:{id:String(index),sectionId,runs:[],structureEditable:true,pageBreakBefore:index===2},
 }));
 const pages=previewPages(blocks);
 expect(pages.map(page=>page.blocks.map(item=>item.index))).toEqual([[0],[1],[2],[3]]);
 const describePages=(sections:SectionInfo[],evenAndOddHeaders=true)=>layoutPreviewPages(pages,sections,evenAndOddHeaders).map(page=>[
  page.section?.id,page.number,page.blankBefore,page.variant,
 ]);
 expect(describePages([first,second,third])).toEqual([
  ['a',1,false,'default'],['b',3,true,'first'],['b',4,false,'even'],['c',5,false,'default'],
 ]);
 expect(describePages([first,{...second,breakType:'evenPage'},third])).toEqual([
  ['a',1,false,'default'],['b',2,false,'first'],['b',3,false,'default'],['c',4,false,'even'],
 ]);
 expect(describePages([first,second,third],false)).toEqual([
  ['a',1,false,'default'],['b',3,true,'first'],['b',4,false,'default'],['c',5,false,'default'],
 ]);
 expect(describePages([{...first,pageNumberStart:6},second,third]).at(-1)?.[1]).toBe(5);
 expect(describePages([first,{...second,pageNumberStart:8},third]).at(-1)?.[1]).toBe(5);
});

it('pads a requested even start after two explicit pages and counts the blank only once',()=>{
 const first={...section,id:'a'};
 const second={...section,id:'b',breakType:'evenPage'};
 const blocks:Snapshot['blocks']=['a','a','b'].map((sectionId,index)=>({
  id:String(index),type:'paragraph',paragraph:{id:String(index),sectionId,runs:[],structureEditable:true,pageBreakBefore:index===1},
 }));
 const pages=layoutPreviewPages(previewPages(blocks),[first,second],true);
 expect(pages.map(page=>[page.number,page.blankBefore,page.variant])).toEqual([
  [1,false,'default'],[2,false,'even'],[4,true,'even'],
 ]);
});

it('starts a new preview page after the last explicit column break',()=>{
 const columns={...section,columns:2};
 const blocks:Snapshot['blocks']=[true,true,false].map((columnBreakAfter,index)=>({
  id:String(index),type:'paragraph',paragraph:{id:String(index),sectionId:columns.id,runs:[],columnBreakAfter},
 }));
 expect(previewPages(blocks,[columns]).map(page=>page.blocks.map(item=>item.index))).toEqual([[0,1],[2]]);
 expect(previewPages(blocks,[section]).map(page=>page.blocks.map(item=>item.index))).toEqual([[0],[1],[2]]);
});

it('labels explicit next-page sections with equal columns and preserves parity across the break',()=>{
 const first={...section,id:'a',startBlock:0,endBlock:2,columns:2,simplePageFlow:true,firstPage:true,pageNumberStart:3};
 const next={...section,id:'b',startBlock:3,endBlock:4,columns:2,simplePageFlow:true,pageNumberStart:26,pageNumberFormat:'upperLetter'};
 const blocks:Snapshot['blocks']=['a','a','a','b','b'].map((sectionId,index)=>({
  id:String(index),type:'paragraph',paragraph:{id:String(index),sectionId,runs:[],pageBreakAfter:index===0||index===1||index===3},
 }));
 const model=layoutPreviewPages(previewPages(blocks,[first,next]),[first,next],true);
 expect(model.map(page=>[page.section?.id,page.number,page.pageLabel,page.variant])).toEqual([
  ['a',1,'3','first'],['a',2,'4','even'],['a',3,'5','default'],['b',4,'Z','even'],['b',5,'AA','default'],
 ]);
});


it('keeps physical blank pages independent of explicit section number restarts',()=>{
 const first={...section,id:'a',pageNumberStart:8};
 const second={...section,id:'b',breakType:'evenPage',pageNumberStart:7};
 const third={...section,id:'c'};
 const plan=previewPageLayout([first,first,second,third],true);
 expect(plan.map(page=>[page.number,page.blankBefore,page.variant])).toEqual([
  [1,false,'even'],[2,false,'default'],[4,true,'default'],[5,false,'even'],
 ]);
 const afterContinuous={...section,id:'d',breakType:'continuous',pageNumberStart:4};
 expect(previewPageLayout([first,afterContinuous,{...second,breakType:'oddPage'}],true).at(-1)?.blankBefore).toBe(false);
});

it('keeps a matching single-column continuous section on the current paper', () => {
 const first = {...section,id:'a',simplePageFlow:true,startBlock:0,endBlock:1};
 const continued = {...section,id:'b',simplePageFlow:true,startBlock:2,endBlock:4,breakType:'continuous'};
 const ending = {...section,id:'c',simplePageFlow:true,startBlock:5,endBlock:5,breakType:'evenPage'};
 const blocks:Snapshot['blocks'] = ['a','a','b','b','b','c'].map((sectionId,index) => ({
  id:String(index),type:'paragraph',paragraph:{id:String(index),sectionId,runs:[],pageBreakBefore:index===4},
 }));
 const sections = [first,continued,ending];
 const pages = previewPages(blocks,sections);
 expect(pages.map(page => page.blocks.map(block => block.index))).toEqual([[0,1,2,3],[4],[5]]);
 expect(pages.flatMap(page => page.blocks.filter(block => block.continuousSectionStart).map(block => block.index))).toEqual([2]);
 expect(layoutPreviewPages(pages,sections,true).map(page=>[page.number,page.variant,page.blankBefore])).toEqual([
  [1,'default',false],[2,'even',false],[4,'even',true],
 ]);
 for (const different of [
  {...continued,columns:2},
  {...continued,simplePageFlow:false},
  {...continued,page:{...continued.page,top:2160}},
  {...continued,pageNumberStart:7},
  {...continued,firstPage:true},
 ]) {
  expect(previewPages(blocks,[first,different,ending])[0]?.blocks.map(block=>block.index)).toEqual([0,1]);
 }
});

it('counts a known single-column next-column section as a physical next page', () => {
 const sections = [
  {...section,id:'a',simplePageFlow:true,startBlock:0,endBlock:0},
  {...section,id:'b',simplePageFlow:true,startBlock:1,endBlock:1,breakType:'nextColumn'},
  {...section,id:'c',simplePageFlow:true,startBlock:2,endBlock:2,breakType:'evenPage'},
 ];
 const blocks:Snapshot['blocks']=sections.map(s=>({id:s.id,type:'paragraph',paragraph:{id:s.id,sectionId:s.id,runs:[]}}));
 const describe = (fixtures:SectionInfo[]) => layoutPreviewPages(previewPages(blocks,fixtures),fixtures,true)
  .map(page => [page.number,page.variant,page.blankBefore]);
 expect(describe(sections)).toEqual([[1,'default',false],[2,'even',false],[4,'even',true]]);
 expect(describe(sections.map(s=>({...s,columns:2}))).at(-1)?.[2]).toBe(false);
});

it('shares a paper only when continuous sections share their header and footer sources', () => {
 const slot={kind:'header',variant:'default',sourceSectionId:'a',linked:false,editable:true,text:'running header'} as const;
 const first={...section,id:'a',simplePageFlow:true,headerFooters:[slot]};
 const second={...section,id:'b',simplePageFlow:true,startBlock:1,endBlock:1,breakType:'continuous',headerFooters:[{...slot,linked:true,text:''}]};
 const blocks:Snapshot['blocks']=[first,second].map(s=>({id:s.id,type:'paragraph',paragraph:{id:s.id,sectionId:s.id,runs:[]}}));
 expect(previewPages(blocks,[first,second])).toHaveLength(1);
 expect(previewPages(blocks,[first,{...second,headerFooters:[{...slot,linked:false,sourceSectionId:'b'}]}])).toHaveLength(2);
});
