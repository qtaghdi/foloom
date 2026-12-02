import { expect, it, vi } from 'vitest';
import { parseClipboardHTML, parseListClipboardTemplate, clipboardHTML } from '../src/docx/clipboard';
import { continuousInput } from '../src/docx/continuous-input';
import { StructureDraft } from '../src/docx/structure-draft';
import type { Snapshot } from '../src/docx/contracts';

it('extracts bounded text and basic style from inert markup without adding active resources', () => {
 const fetcher=vi.spyOn(globalThis,'fetch');
 const result=parseClipboardHTML('<p>plain<strong>B</strong><em style="color:rgb(17,34,51);font-size:14pt">I</em><a href="https://example.invalid">link</a><img src="https://example.invalid/image" onerror="alert(1)" alt="image"></p><p><br>second</p><script>alert(1)</script><iframe src="https://example.invalid"></iframe>',document)!;
 expect(result.text).toBe('plainBIlinkimage\n\nsecond');
 expect(result.paragraphs[0]?.[1]?.style?.bold).toBe(true);
 expect(result.paragraphs[0]?.[2]?.style).toMatchObject({italic:true,color:'#112233',sizeHalfPoints:28});
 expect(result.stripped).toBe(true);expect(document.querySelector('img,script,iframe')).toBeNull();expect(fetcher).not.toHaveBeenCalled();
});
it('preserves empty clipboard paragraphs and refuses excessive nesting and markup size', () => {
 expect(parseClipboardHTML('<p></p><p></p><p>last</p>',document)?.text).toBe('\n\nlast');
 expect(parseClipboardHTML('<div>'.repeat(40)+'deep'+'</div>'.repeat(40),document)).toBeUndefined();
 expect(parseClipboardHTML('x'.repeat(1024*1024+1),document)).toBeUndefined();
});
it('encodes only known clipboard styles and escaped text', () => {
 const html=clipboardHTML([[{text:'<img>&\ntext',style:{bold:true,font:'name; color:red'}}]]);
 expect(html).toContain('&lt;img&gt;&amp;<br>text');expect(html).not.toContain('<img>');
 expect(html).toContain('font-family:&quot;name; color:red&quot;');
});
it('keeps literal tabs, repeated spaces and line breaks in copied basic formatting', () => {
 const result=parseClipboardHTML(clipboardHTML([[{text:'  left\t two  words\n tail ',style:{bold:true}}]]),document)!;
 expect(result.text).toBe('  left\t two  words\n tail ');
 expect(result.paragraphs[0]).toMatchObject([{style:{bold:true}}]);
 expect(parseClipboardHTML('<p>left\t two  words</p>',document)?.text).toBe('left two words');
});

it('copies the displayed fonts for a backward selection inside a mixed-script run', () => {
 const snapshot: Snapshot = {
  id:'s', name:'mixed.docx', revision:1, sequence:0, warnings:[],
  blocks:[{id:'p',type:'paragraph',paragraph:{id:'p',structureEditable:true,runs:[
   {id:'r',text:'Latin 한글\tテスト end',editable:true,bold:true,italic:false,font:'Courier New',eastAsiaFont:'Hiragino Sans'},
  ]}}],
 };
 const draft=new StructureDraft(snapshot);
 const selection={anchor:{runId:'r',offset:14},focus:{runId:'r',offset:2}};
 const rich=draft.selectedRich(selection)!;
 const copied=parseClipboardHTML(clipboardHTML(rich),document)!;
 expect(copied.text).toBe(draft.selectedText(selection));
 expect(copied.paragraphs[0].map(({text,style})=>[text,style?.font,style?.bold])).toEqual([
  ['tin ','Courier New',true], ['한글','Hiragino Sans',true], ['\t','Courier New',true],
  ['テスト','Hiragino Sans',true], [' e','Courier New',true],
 ]);
});

it('round-trips inherited underline and strike while normalizing unsupported decoration', () => {
 const source='<p><u>하나 <s>둘</s><span style="text-decoration:none"> 셋</span></u><span style="text-decoration-line:line-through overline"> 넷</span></p>';
 const result=parseClipboardHTML(source,document)!;
 expect(result.stripped).toBe(true);
 expect(result.paragraphs[0].map(({text,style})=>[text,style?.underline,style?.strike]))
  .toEqual([['하나 ',true,false],['둘',true,true],[' 셋',true,false],[' 넷',false,true]]);
 const restored=parseClipboardHTML(clipboardHTML(result.paragraphs),document)!;
 expect(restored.paragraphs).toEqual(result.paragraphs);
 expect(restored.stripped).toBe(false);
});
it('keeps prefix and suffix source formatting separate from pasted character styles', () => {
 const snapshot:Snapshot={id:'s',name:'x.docx',revision:1,sequence:0,warnings:[],blocks:[{id:'p',type:'paragraph',paragraph:{id:'p',structureEditable:true,runs:[{id:'r',text:'prefix suffix',editable:true,bold:true,italic:false}]}}]};
 const draft=new StructureDraft(snapshot);
 draft.replaceRich({anchor:{runId:'r',offset:7},focus:{runId:'r',offset:7}},[[{text:'new',style:{bold:false,italic:true,color:'#112233'}}]]);
 const runs=draft.operations()[0]?.paragraphs[0]?.runs;
 expect(runs).toEqual([{sourceId:'r',text:'prefix '},{sourceId:'r',text:'new',style:{bold:false,italic:true,color:'#112233'}},{sourceId:'r',text:'suffix'}]);
});

it('copies whole local list trees without inheriting the destination style or reusing the source identity', () => {
 const rows = [
  {text:'plain target'}, {text:'root',id:4,level:0}, {text:'child',id:4,level:1}, {text:'next root',id:4,level:0},
  {text:'other list',id:8,level:0}, {text:'protected'}, {text:'different group'},
 ];
 const level = (level:number) => ({level,kind:'decimal',text:level===0?'%1.':'%1.%2.',start:1});
 const snapshot:Snapshot = {id:'s',name:'x.docx',revision:1,sequence:0,warnings:[],lists:[
  {id:4,levels:[level(0),level(1)]},{id:8,levels:[level(0)]},
 ],blocks:rows.map((row,index)=>({id:`p${index}`,type:'paragraph',paragraph:{
  id:`p${index}`,structureEditable:index!==5,styleId:row.id?'ListStyle':undefined,
  list:row.id?{id:row.id,level:row.level}:undefined,
  runs:[{id:`r${index}`,text:row.text,editable:index!==5,bold:index===2,italic:false}],
 }}))};
 const draft = new StructureDraft(snapshot);
 const caret = (index:number,offset=0) => ({anchor:{runId:`r${index}`,offset},focus:{runId:`r${index}`,offset}});
 const selected = {anchor:{runId:'r2',offset:5},focus:{runId:'r1',offset:0}};
 expect(draft.copyLocalList({anchor:{runId:'r1',offset:0},focus:{runId:'r1',offset:4}},'root')).toBeUndefined();
 const text = draft.selectedText(selected)!;
 const token = draft.copyLocalList(selected,text)!.token;
 expect(token).toBeTruthy();
 expect(draft.pasteLocalList(caret(3),token,text)).toBeUndefined();
 expect(draft.pasteLocalList(caret(6),token,text)).toBeUndefined();
 expect(draft.pasteLocalList(caret(0,1),token,text)).toBeUndefined();
 expect(draft.pasteLocalList(caret(0),token,'other text')).toBeUndefined();
 expect(new StructureDraft(snapshot).pasteLocalList(caret(0),token,text)).toBeUndefined();
 expect(draft.pasteLocalList(caret(0),token,text)).toBeTruthy();
 const plan = draft.operations()[0]!.paragraphs;
 expect(plan.slice(0,5).map(p=>[p.sourceId,p.newIdentity??false])).toEqual([
  ['p1',true],['p2',true],['p0',false],['p1',false],['p2',false],
 ]);
 expect(draft.snapshot().blocks.slice(0,5).map(block=>block.type==='paragraph'&&[
  block.paragraph.styleId,block.paragraph.list?.level,block.paragraph.listLabel,
 ])).toEqual([
  ['ListStyle',0,'1.'], ['ListStyle',1,'1.1.'], [undefined,undefined,undefined], ['ListStyle',0,'2.'], ['ListStyle',1,'2.1.'],
 ]);
});

it('transfers only a complete supported list to a new destination definition', () => {
 const list={kind:'decimal' as const,start:10,compound:true};
 const rows=['plain target','root','child','grandchild','next root'];
 const levels=[0,1,2,0];
 const snapshot:Snapshot={id:'s',name:'x.docx',revision:1,sequence:0,warnings:[],lists:[{
  id:4,template:list,levels:[0,1,2].map(level=>({level,kind:'decimal',text:['%1.','%1.%2.','%1.%2.%3.'][level]!,start:level===0?10:1})),
 }],blocks:rows.map((text,index)=>({id:'p'+index,type:'paragraph',paragraph:{
  id:'p'+index,structureEditable:true,list:index===0?undefined:{id:4,level:levels[index-1]},
  runs:[{id:'r'+index,text,editable:true,bold:index===1,italic:false,paragraphStyleOnly:index===0}],
 }}))};
 const source=new StructureDraft(snapshot);
 const selection={anchor:{runId:'r1',offset:0},focus:{runId:'r4',offset:9}};
 const text=source.selectedText(selection)!;
 const clipboard=source.copyLocalList(selection,text)!;
 expect(clipboard.template).toEqual({version:1,list,levels});
 const half={...selection,focus:{runId:'r3',offset:10}};
 expect(source.copyLocalList(half,source.selectedText(half)!)?.template).toBeUndefined();
 const rich=parseClipboardHTML(clipboardHTML(source.selectedRich(selection)!),document)!;
 const encoded=JSON.stringify(clipboard.template);
 const parsed=parseListClipboardTemplate(encoded,text,rich)!;
 expect(parsed.paragraphs).toHaveLength(4);
 expect(parseListClipboardTemplate(encoded,'another text',rich)).toBeUndefined();
 expect(parseListClipboardTemplate(JSON.stringify({...clipboard.template,levels:[0,2,2,0]}),text,rich)).toBeUndefined();
 expect(parseListClipboardTemplate(JSON.stringify({...clipboard.template,list:{...list,sourceId:4}}),text,rich)).toBeUndefined();
 const target=new StructureDraft({...snapshot,id:'other'});
 const first={runId:'r0',offset:0};
 expect(target.pasteListTemplate({anchor:{...first,offset:1},focus:{...first,offset:1}},clipboard.token,parsed.template,parsed.paragraphs,'list_1')).toBeUndefined();
 expect(target.pasteListTemplate({anchor:first,focus:first},clipboard.token,parsed.template,parsed.paragraphs,'list_1')).toBeTruthy();
 const paragraphs=target.operations()[0]!.paragraphs;
 expect(paragraphs.slice(0,4).map(p=>[p.newIdentity,p.styleDefaults,p.sourceId,p.format!.list])).toEqual(
  levels.map(level=>[true,true,'p0',{key:'list_1',level}]));
 expect(paragraphs[0]!.runs[0]!.style?.bold).toBe(true);
 expect(paragraphs[4]!.sourceId).toBe('p0');
 const view=target.snapshot([{...list,key:'list_1'}]);
 expect(view.blocks.slice(0,4).map(p=>p.type==='paragraph'&&p.paragraph.listLabel)).toEqual(['10.','10.1.','10.1.1.','11.']);
});

it('scopes text-only paste to one active keyboard shortcut', () => {
 const root=document.createElement('div');
 root.innerHTML='<span data-docx-run="r">start</span>';
 document.body.append(root);
 try {
  const node=root.firstElementChild!.firstChild!;
  document.getSelection()!.setBaseAndExtent(node,5,node,5);
  const replace=vi.fn(()=>true);
  const pasteRich=vi.fn(()=>true);
  let saving=false;
  const input=continuousInput(()=>root,{
   history:vi.fn(),snapshot:()=>({id:'s',name:'x.docx',revision:1,sequence:0,warnings:[],blocks:[]}),
   saving:()=>saving,edit:vi.fn(),replace,delete:()=>false,structure:()=>false,
   composition:vi.fn(),refresh:vi.fn(),text:()=>undefined,focus:vi.fn(),notice:vi.fn(),
   pasteMode:()=>'basic',pasteRich,richText:()=>undefined,
  });
  const shortcut=()=>input.keydown(new KeyboardEvent('keydown',{key:'V',shiftKey:true,metaKey:true}));
  const paste=()=>{
   const event=new Event('paste',{cancelable:true});
   Object.defineProperty(event,'clipboardData',{value:{getData:(kind:string)=>kind==='text/html'?'<b>formatted</b>':'formatted'}});
   input.paste(event as ClipboardEvent);
  };

  shortcut();
  paste();
  expect(replace).toHaveBeenCalledTimes(1);
  expect(pasteRich).not.toHaveBeenCalled();

  shortcut();
  input.endPasteShortcut();
  paste();
  expect(pasteRich).toHaveBeenCalledTimes(1);

  shortcut();
  saving=true;
  paste();
  saving=false;
  paste();
  expect(pasteRich).toHaveBeenCalledTimes(2);
  expect(replace).toHaveBeenCalledTimes(1);
 } finally {
  root.remove();
 }
});
