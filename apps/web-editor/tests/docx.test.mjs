import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import vm from 'node:vm';
import test from 'node:test';
import ts from 'typescript';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const nativeRequire = createRequire(import.meta.url);
function loadModule(path, globals) {
  const module = { exports: {} };
  const code = ts.transpileModule(readFileSync(path, 'utf8'), {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  }).outputText;
  vm.runInNewContext(code, { ...globals, module, exports: module.exports,
    require: (name) => name.startsWith('.') ? loadModule(resolve(dirname(path), `${name}.ts`), globals) : nativeRequire(name),
  });
  return module.exports;
}
const snapshot = { id: 'docx-session', name: 'test.docx', revision: 1, sequence: 0,
  blocks: [{ id: 'p1', type: 'paragraph', paragraph: { id: 'p1', runs: [
    { id: 'r1', text: 'old', editable: true, bold: false, italic: false },
  ] } }], warnings: [] };
const edit = { type: 'replace_run_text', targetId: 'r1', expectedText: 'old', text: 'draft' };
function fixture() {
  const state = { writes: [], statuses: [], renders: [], focuses: [], errors: [], enabled: [], events: [] };
  let handler = async (_url, init) => {
    if (_url.startsWith('/api/save')) return { ok: true, json: async () => ({ id: snapshot.id, revision: snapshot.revision, name: snapshot.name }) };
    if (init?.method === 'POST') state.writes.push(JSON.parse(init.body));
    return { ok: true, json: async () => ({ ...snapshot, revision: init?.method === 'POST' ? 2 : 1 }) };
  };
  class EventSource {
    constructor(url) { this.url = url; state.events.push(this); }
    addEventListener(_name, listener) { this.listener = listener; }
    close() { this.closed = true; }
  }
  const { DocumentController } = loadModule(resolve(root, 'src/docx/controller.ts'), {
    fetch: (...args) => handler(...args), EventSource, URLSearchParams,
  });
  const controller = new DocumentController({
    render: (s, focus) => { state.renders.push(s); state.focuses.push(focus); }, status: (...args) => state.statuses.push(args),
    error: (e) => state.errors.push(e), canSave: (v) => state.enabled.push(v),
  });
  return { state, controller, fetch: (next) => { handler = next; } };
}

test('DOCX batches save against the inspected session and revision', async () => {
  const f = fixture(); await f.controller.load(); f.controller.edit(edit); await f.controller.save();
  assert.equal(f.state.writes.length, 1);
  assert.equal(f.state.writes[0].sessionId, snapshot.id);
  assert.equal(f.state.writes[0].baseRevision, 1);
  assert.deepEqual(f.state.writes[0].operations, [edit]);
  assert.equal(f.controller.hasDrafts(), false);
  assert.equal(f.state.renders.at(-1).revision, 2);
});

test('DOCX lost write responses retain drafts and block retries', async () => {
  const f = fixture(); await f.controller.load(); f.controller.edit(edit);
  let calls = 0;
  f.fetch(async () => { calls++; throw new Error('response lost'); });
  await f.controller.save(); await f.controller.save();
  assert.equal(calls, 1);
  assert.equal(f.controller.hasDrafts(), true);
  assert.equal(f.state.enabled.at(-1), false);
  assert.equal(f.state.renders.length, 1);
  assert.equal(f.state.statuses.at(-1)[1], 'failed');
});

test('DOCX remote commits preserve drafts and require explicit recovery', async () => {
  const f = fixture(); await f.controller.load(); f.controller.edit(edit);
  f.state.events.at(-1).listener({ data: JSON.stringify({ type: 'docx.committed', sequence: 1, revision: 2, actor: 'ai' }) });
  await f.controller.save();
  assert.equal(f.controller.hasDrafts(), true);
  assert.equal(f.state.writes.length, 0);
  assert.equal(f.state.renders.length, 1);
  assert.equal(f.state.events.at(-1).closed, true);
  await f.controller.load();
  assert.equal(f.controller.hasDrafts(), false);
});

test('DOCX connection failure cannot silently resume writes', async () => {
  const f = fixture(); await f.controller.load(); f.state.events.at(-1).onerror();
  f.controller.edit(edit); await f.controller.save();
  assert.equal(f.state.writes.length, 0);
  assert.equal(f.state.enabled.at(-1), false);
});

test('DOCX invalid snapshots do not report a successful save', async () => {
  const f = fixture(); await f.controller.load(); f.controller.edit(edit);
  f.fetch(async () => ({ ok: true, json: async () => ({ ...snapshot, blocks: [{ type: 'unknown' }] }) }));
  await f.controller.save();
  assert.equal(f.controller.hasDrafts(), true);
  assert.equal(f.state.statuses.at(-1)[1], 'failed');
});

test('DOCX reverted drafts do not create a write', async () => {
  const f = fixture(); await f.controller.load(); f.controller.edit(edit);
  f.controller.edit({ ...edit, text: edit.expectedText }); await f.controller.save();
  assert.equal(f.state.writes.length, 0);
});

test('DOCX closed event sources cannot interrupt a newer save', async () => {
  const f = fixture(); await f.controller.load(); f.controller.edit(edit);
  const oldSource = f.state.events.at(-1);
  let finish;
  f.fetch(() => new Promise((resolve) => { finish = resolve; }));
  const pending = f.controller.save();
  oldSource.onerror();
  oldSource.listener({ data: JSON.stringify({ type: 'docx.reload', sequence: 1, revision: 2 }) });
  finish({ ok: true, json: async () => ({ ...snapshot, revision: 2 }) });
  await pending;
  f.controller.edit({ ...edit, targetId: 'r2', text: 'next' });
  assert.equal(f.state.enabled.at(-1), true);
  assert.equal(f.state.statuses.some(([, state]) => state === 'failed'), false);
});

test('DOCX rejects unsupported draft text before sending and accepts corrected emoji text', async () => {
  const f = fixture(); await f.controller.load();
  f.controller.edit({ ...edit, text: 'two\x01columns' }); await f.controller.save();
  assert.equal(f.state.writes.length, 0); assert.equal(f.state.enabled.at(-1), false);
  f.controller.edit({ ...edit, text: '문서 😀' });
  assert.equal(f.state.enabled.at(-1), true); await f.controller.save();
  assert.equal(f.state.writes.length, 1);
});

test('DOCX coalesces save requests until IME commits its final draft', async () => {
  const f = fixture(); await f.controller.load(); f.controller.composition(true);
  const first = f.controller.save(), second = f.controller.save();
  assert.equal(f.state.writes.length, 0);
  await f.controller.load();
  assert.equal(f.state.renders.length, 1);
  f.controller.edit({ ...edit, text: '한글 日本語 中文' });
  f.controller.composition(false);
  assert.deepEqual(await Promise.all([first, second]), [true, true]);
  assert.equal(f.state.writes.length, 1);
  assert.equal(f.state.writes[0].operations[0].text, '한글 日本語 中文');
});

test('DOCX cancels queued IME saves on remote conflict and preserves final input', async () => {
  const f = fixture(); await f.controller.load(); f.controller.composition(true);
  const pending = f.controller.save();
  f.state.events.at(-1).listener({ data: JSON.stringify({ type: 'docx.committed', sequence: 1, revision: 2, actor: 'ai' }) });
  assert.equal(await pending, false);
  assert.equal(f.state.statuses.at(-1)[1], 'conflicted');
  f.controller.edit({ ...edit, text: '조합 보존' }); f.controller.composition(false);
  assert.equal(await f.controller.save(), false);
  assert.equal(f.state.writes.length, 0);
  assert.equal(f.controller.hasDrafts(), true);
  assert.equal(f.state.renders.length, 1);
});

test('DOCX disposal resolves an outstanding composition save without writing', async () => {
  const f = fixture(); await f.controller.load(); f.controller.composition(true);
  const pending = f.controller.save(); f.controller.dispose();
  assert.equal(await pending, false);
  f.controller.composition(false);
  assert.equal(f.state.writes.length, 0);
});

test('DOCX draft undo coalesces typing and never also restores server history', async () => {
  const f = fixture(); await f.controller.load();
  f.controller.edit({...edit,text:'a'}); f.controller.edit({...edit,text:'ab'});
  assert.equal(await f.controller.restore('undo'),true);
  assert.equal(f.controller.hasDrafts(),false);
  assert.equal(f.state.renders.at(-1).blocks[0].paragraph.runs[0].text,'old');
  assert.equal(f.state.writes.length,0);
  assert.equal(await f.controller.restore('redo'),true);
  assert.equal(f.state.renders.at(-1).blocks[0].paragraph.runs[0].text,'ab');
  f.controller.edit({...edit,text:'new branch'});
  assert.equal(await f.controller.restore('redo'),false);
  assert.equal(f.state.writes.length,0);
});

test('DOCX server undo uses current revision once and a lost response blocks retries', async () => {
  const f=fixture();
  f.fetch(async()=>({ok:true,json:async()=>({...snapshot,history:{undo:1,redo:0,undoActor:'ai'}})}));
  await f.controller.load();const writes=[];
  f.fetch(async(url,init)=>{writes.push([url,JSON.parse(init.body)]);throw new Error('lost response');});
  assert.equal(await f.controller.restore('undo'),false);
  assert.equal(await f.controller.restore('undo'),false);
  assert.equal(writes.length,1);
  assert.equal(writes[0][0],'/api/docx/history');
  assert.deepEqual(writes[0][1],{sessionId:snapshot.id,baseRevision:1,direction:'undo'});
  assert.equal(f.state.renders.length,1);
  assert.equal(f.state.statuses.at(-1)[1],'failed');
});

test('DOCX style drafts participate in undo, redo and one revisioned save batch',async()=>{
 const f=fixture();await f.controller.load();
 assert.equal(f.controller.editStyle({id:'Custom',name:'제목',kind:'paragraph',run:{bold:true}}),true);
 assert.equal(f.controller.hasDrafts(),true);assert.equal(f.controller.styles().length,1);
 await f.controller.restore('undo');assert.equal(f.controller.hasDrafts(),false);assert.equal(f.controller.styles().length,0);
 await f.controller.restore('redo');await f.controller.save();
 assert.equal(f.state.writes.length,1);
 assert.equal(f.state.writes[0].operations[0].type,'define_style');
 assert.equal(f.state.writes[0].operations[0].styleDefinition.id,'Custom');
 assert.equal(f.controller.hasDrafts(),false);
});

test('DOCX style inheritance can be corrected before an invalid draft reaches the server',async()=>{
 const f=fixture();await f.controller.load();
 f.controller.editStyle({id:'A',name:'A',kind:'paragraph',basedOn:'B'});
 f.controller.editStyle({id:'B',name:'B',kind:'paragraph',basedOn:'A'});
 assert.equal(await f.controller.save(),false);assert.equal(f.state.writes.length,0);
 f.controller.editStyle({id:'B',kind:'paragraph',basedOn:''});
 assert.equal(await f.controller.save(),true);assert.equal(f.state.writes.length,1);
});

test('DOCX section drafts share one revisioned save and undo history with text',async()=>{
 const f=fixture();
 const section={id:'section-current',startBlock:0,endBlock:0,page:{width:11906,height:16838,top:1440,right:1440,bottom:1440,left:1440},orientation:'portrait',columns:1,columnSpace:720,breakType:'nextPage',editable:true};
 const operations=[];
 f.fetch(async(_url,init)=>{
  if(init?.method==='POST')operations.push(JSON.parse(init.body));
  return {ok:true,json:async()=>({...snapshot,sections:[section],revision:init?.method==='POST'?2:1})};
 });
 await f.controller.load();
 assert.equal(f.controller.editSection(section.id,{width:16838,height:11906,orientation:'landscape'}),true);
 assert.equal(f.controller.sections()[0].page.width,16838);
 await f.controller.restore('undo');assert.equal(f.controller.sections()[0].page.width,11906);
 await f.controller.restore('redo');assert.equal(f.controller.sections()[0].page.width,16838);
 assert.equal(f.controller.editSection(section.id,{left:50000}),false);
 assert.equal(f.controller.editSection('stale',{columns:2}),false);
 f.controller.edit(edit);await f.controller.save();
 assert.equal(operations.length,1);
 assert.equal(operations[0].baseRevision,1);
 assert.deepEqual(operations[0].operations.map(op=>op.type),['update_section','replace_run_text']);
 assert.equal(operations[0].operations[0].section.orientation,'landscape');
});

test('DOCX merges header variants in a section draft and restores their undo history',async()=>{
 const f=fixture(),slots=['header','footer'].flatMap(kind=>['default','first','even'].map(variant=>({kind,variant,text:'',linked:false,editable:true})));
 const section={id:'s',startBlock:0,endBlock:0,page:{width:11906,height:16838,top:1440,right:1440,bottom:1440,left:1440},orientation:'portrait',columns:1,columnSpace:720,breakType:'nextPage',editable:true,headerFooters:slots};
 const writes=[];
 f.fetch(async(_url,init)=>{if(init?.method==='POST')writes.push(JSON.parse(init.body));return {ok:true,json:async()=>({...snapshot,sections:[section],revision:init?.method==='POST'?2:1})};});
 await f.controller.load();
 assert.equal(f.controller.editSection('s',{headerFooters:[{kind:'header',variant:'default',text:'title'}]}),true);
 assert.equal(f.controller.editSection('s',{firstPage:true,headerFooters:[{kind:'footer',variant:'first',text:'first footer'}]}),true);
 await f.controller.restore('undo');assert.equal(f.controller.sections()[0].headerFooters.find(s=>s.kind==='header'&&s.variant==='default').text,'title');assert.equal(f.controller.sections()[0].firstPage,undefined);
 await f.controller.restore('redo');await f.controller.save();
 assert.equal(writes.length,1);assert.equal(writes[0].operations.length,1);assert.equal(writes[0].operations[0].section.headerFooters.length,2);
 assert.equal(writes[0].operations[0].section.firstPage,true);
});

test('DOCX replace all uses one draft undo and retains run styles outside matches', async () => {
  const f = fixture();
  const original={...snapshot,blocks:[{id:'p1',type:'paragraph',paragraph:{id:'p1',structureEditable:true,runs:[
    {id:'r1',text:'pre AB',editable:true,bold:true,italic:false},
    {id:'r2',text:'C ABC post',editable:true,bold:false,italic:true},
  ]}}]};
  f.fetch(async (_url,init)=>{
    if(init?.method==='POST')f.state.writes.push(JSON.parse(init.body));
    return {ok:true,json:async()=>({...original,revision:init?.method==='POST'?2:1})};
  });
  const range=(runA,start,runB,end)=>({anchor:{runId:runA,offset:start},focus:{runId:runB,offset:end}});
  const matches=[range('r1',4,'r2',1),range('r2',2,'r2',5)];
  await f.controller.load();
  assert.equal(f.controller.replaceSearchMatches([range('missing',0,'missing',1),matches[1]],'X'),false);
  assert.equal(f.controller.hasDrafts(),false);
  assert.equal(f.controller.replaceSearchMatches(matches,'X'),true);
  assert.equal(f.state.renders.at(-1).blocks[0].paragraph.runs.map(run=>run.text).join(''),'pre X X post');
  assert.equal(await f.controller.restore('undo'),true);
  assert.equal(f.state.renders.at(-1).blocks[0].paragraph.runs.map(run=>run.text).join(''),'pre ABC ABC post');
  assert.equal(await f.controller.restore('redo'),true);
  await f.controller.save();
  const writes=f.state.writes;
  assert.equal(writes.length,1);
  const operation=writes[0].operations[0];
  assert.equal(operation.type,'replace_paragraphs');
  assert.equal(operation.paragraphs[0].runs[0].sourceId,'r1');
  assert.equal(operation.paragraphs[0].runs.at(-1).sourceId,'r2');
});

test('continuous typing in a long document captures one undo state per group', async () => {
  const f = fixture();
  const blocks = Array.from({ length: 1000 }, (_, index) => {
    const id = `p-${index}`;
    return { id, type: 'paragraph', paragraph: { id, structureEditable: true, runs: [
      { id: `r-${index}`, text: '원본', editable: true, bold: false, italic: false },
    ] } };
  });
  f.fetch(async () => ({ ok: true, json: async () => ({ ...snapshot, blocks }) }));
  await f.controller.load();
  const draft = f.controller.structureDraft;
  const capture = draft.capture.bind(draft);
  let captures = 0;
  draft.capture = () => { captures++; return capture(); };
  for (let i = 1; i <= 20; i++) {
    f.controller.edit({type:'replace_run_text',targetId:'r-999',expectedText:'원본',text:'입력'.repeat(i)});
  }
  assert.equal(captures, 1);
  assert.equal(await f.controller.restore('undo'), true);
  assert.equal(f.state.renders.at(-1).blocks.at(-1).paragraph.runs[0].text, '원본');
});

test('DOCX focuses the empty leading paragraph only after the table operation commits', async () => {
  const f = fixture();
  const table = { id: 'table', type: 'table', tableEditable: false, prependParagraph: true, rows: [] };
  const newParagraph = { ...snapshot.blocks[0], id: 'paragraph-2', paragraph: {
    id: 'paragraph-2', structureEditable: true,
    runs: [{ ...snapshot.blocks[0].paragraph.runs[0], id: 'run-2', text: '' }],
  } };
  f.fetch(async (_url, init) => ({
    ok: true,
    json: async () => init?.method === 'POST'
      ? { ...snapshot, revision: 2, blocks: [newParagraph, { ...table, prependParagraph: false }] }
      : { ...snapshot, blocks: [table] },
  }));
  await f.controller.load();
  assert.equal(f.controller.editTable({ type: 'update_table', targetId: table.id, table: { action: 'insert_body_paragraph_before' } }), true);
  assert.equal(f.state.focuses.at(-1), undefined);
  assert.equal(await f.controller.save(), true);
  const focus = f.state.focuses.at(-1);
  assert.equal(focus.runId, 'run-2');
  assert.equal(focus.start, 0);
  assert.equal(focus.end, 0);
});

test('DOCX Enter at a heading end uses the imported following style in draft and save', () => {
  const {StructureDraft} = loadModule(resolve(root, 'src/docx/structure-draft.ts'), {});
  const run = {id:'r1', text:'Project 한글', editable:true, bold:true, italic:true, sizeHalfPoints:28, characterStyleId:'Accent', eastAsiaFont:'Noto Serif CJK KR', paragraphStyleOnly:false};
  const heading = {id:'p1', styleId:'Heading', outlineLevel:0, structureEditable:true, layout:{before:480}, runs:[run]};
  const following = {id:'Body', layout:{after:200}, run:{id:'', text:'', editable:true, bold:false, italic:false, sizeHalfPoints:24}};
  const file = {...snapshot, styles:[{id:'Heading', following}], blocks:[{id:'p1', type:'paragraph', paragraph:heading}]};
  const end = {runId:run.id, offset:run.text.length};
  const selection = {anchor:end, focus:end};
  const draft = new StructureDraft(file);
  const focus = draft.replace(selection, '\n', false, undefined, true);
  assert.ok(focus);
  draft.edit(focus.runId, 'New body 한글');
  const [left, right] = draft.snapshot().blocks.map(block => block.paragraph);
  assert.equal(left.styleId, 'Heading');
  assert.equal(left.runs[0].characterStyleId, 'Accent');
  assert.equal(left.runs[0].eastAsiaFont, 'Noto Serif CJK KR');
  assert.equal(right.styleId, 'Body');
  assert.equal(right.outlineLevel, undefined);
  assert.equal(right.runs[0].sizeHalfPoints, 24);
  assert.equal(right.runs[0].bold, false);
  assert.equal(right.runs[0].italic, false);
  assert.equal(right.runs[0].characterStyleId, undefined);
  assert.equal(right.runs[0].text, 'New body 한글');
  assert.equal(right.layout.before, undefined);
  assert.equal(right.layout.after, 200);
  const saved = draft.operations()[0].paragraphs[1];
  assert.equal(saved.styleDefaults, true);
  assert.equal(saved.newIdentity, true);
  assert.equal(saved.format.styleId, 'Body');
  assert.equal(saved.runs[0].sourceId, 'r1');
  assert.equal(saved.runs[0].useParagraphDefaults, true);

  const middle = {runId:run.id, offset:3};
  for (const [selected, paragraphBreak] of [[selection, false], [{anchor:middle, focus:middle}, true]]) {
    const draft = new StructureDraft(file);
    draft.replace(selected, '\n', false, undefined, paragraphBreak);
    assert.equal(draft.snapshot().blocks[1].paragraph.styleId, 'Heading');
    assert.equal(draft.operations()[0].paragraphs[1].styleDefaults, undefined);
  }
});

test('DOCX repeated Enter at paragraph start leaves native identity and caret with existing content', () => {
  const {StructureDraft} = loadModule(resolve(root, 'src/docx/structure-draft.ts'), {});
  const runs = [
    {id:'r1', text:'Project ', editable:true, bold:true, italic:false},
    {id:'r2', text:'한글', editable:true, bold:false, italic:true},
  ];
  const original = {id:'p1', anchor:'00000042', structureEditable:true, runs};
  const file = {...snapshot, blocks:[{id:original.id,type:'paragraph',paragraph:original}]};
  const draft = new StructureDraft(file);
  const start = {runId:'r1',offset:0};
  for (let count=0; count<2; count++) {
    const focus = draft.replace({anchor:start,focus:start}, '\n', false, undefined, true);
    assert.deepEqual([focus?.runId,focus?.start,focus?.end], ['r1',0,0]);
  }
  const paragraphs = JSON.parse(JSON.stringify(draft.snapshot())).blocks.map(block=>block.paragraph);
  assert.deepEqual(paragraphs.map(p=>p.anchor), [undefined,undefined,'00000042']);
  assert.deepEqual(paragraphs.map(p=>p.runs.map(r=>r.text)), [[''],[''],['Project ','한글']]);
  assert.deepEqual(paragraphs[2].runs.map(r=>r.id), ['r1','r2']);
  const planned = JSON.parse(JSON.stringify(draft.operations()))[0].paragraphs;
  assert.deepEqual(planned.map(p=>p.newIdentity), [true,true,undefined]);
  assert.deepEqual(planned[2].runs.map(r=>r.sourceId), ['r1','r2']);
});
