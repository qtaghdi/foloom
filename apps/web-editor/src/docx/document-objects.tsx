import { createEffect, createMemo, createSignal, For, Match, Show, Switch } from 'solid-js';
import { buttonClass } from '../ui/editor-chrome';
import { t } from '../i18n';
import { scopedDocumentURL } from '../transport/document-scope';
import type { ShapeOperation, MathOperation, MathMatrix, Paragraph, Run, Snapshot } from './contracts';
import { utf8Length } from './validation';

const labels:Record<NonNullable<Run['object']>['kind'],string> = {
  math:'수식',shape:'도형',textbox:'텍스트 상자',toc:'목차',figure_list:'그림 목록',table_list:'표 목록',date_field:'날짜 필드',chart:'차트',smartart:'SmartArt',
  control:'콘텐츠 컨트롤',embedded:'내장 개체',drawing:'그리기 개체',footnote:'각주',endnote:'미주',tracked_insert:'추적 삽입',tracked_delete:'추적 삭제',tracked_move_from:'추적 이동 원본',tracked_move_to:'추적 이동 대상',tracked_format:'추적 서식 변경',
};

type SmartArtItem = { text: string; children: SmartArtItem[] };

function smartArtItems(labels: string[], parents?: number[]): SmartArtItem[] {
  const roots: SmartArtItem[] = [];
  const items = labels.map(text => ({ text, children: [] as SmartArtItem[] }));
  items.forEach((item, index) => {
    const parent = parents?.[index] ?? -1;
    (items[parent]?.children ?? roots).push(item);
  });
  return roots;
}

function SmartArtItems(props: { items: SmartArtItem[]; label?: string }) {
  return <span role="list" aria-label={props.label}
    class={props.label ? 'block min-w-0' : 'block min-w-0 border-s border-slate-300 ps-1.5'}>
    <For each={props.items}>{item=><span role="listitem" class="block break-words">
      <span>{item.text}</span>
      <Show when={item.children.length > 0}><SmartArtItems items={item.children}/></Show>
    </span>}</For>
  </span>;
}

export function ObjectPreview(props:{object:NonNullable<Run['object']>; runID: string}) {
  const label=()=>{
    const object=props.object;
    const name=object.repeatSection?'반복 구역':object.shapeGroup?'도형 그룹':object.importedShape?groupMemberLabels[object.importedShape.kind]:labels[object.kind];
    return (object.kind==='footnote'||object.kind==='endnote')&&object.label ? `${name} ${object.label}` : name;
  };
  return <Switch fallback={<span data-docx-opaque contentEditable={false} aria-label={label()}
    class="inline-block max-w-full break-words rounded border border-slate-300 bg-stone-50 px-1.5 align-middle text-sm">
    <span class="mr-1 text-xs text-slate-600">{label()}{props.object.editable||(props.object.smartArt?.editableItems?.length??0)>0||props.object.repeatSection?.editable||props.object.importedShape?.anchor?.offset?'':' · 읽기 전용'}</span>
    <Show when={props.object.fraction}>{fraction=>
      <span class="inline-grid max-w-full grid-rows-2 text-center align-middle font-serif"
        aria-label={`분자 ${fraction().numerator}, 분모 ${fraction().denominator}`}>
        <span class="border-b border-current px-1">{fraction().numerator}</span>
        <span class="px-1">{fraction().denominator}</span>
      </span>
    }</Show>
    <Show when={props.object.matrix}>{matrix=>
      <span role="math" aria-label={`${matrix().length}행 ${matrix()[0]?.length}열 행렬, ${matrix().map((row,i)=>`${i+1}행 ${row.join(', ')}`).join(', ')}`}
        style={{'grid-template-columns':`repeat(${matrix()[0]?.length}, minmax(0, 1fr))`}}
        class="inline-grid max-w-full gap-x-2 text-center align-middle font-serif">
        <For each={matrix().flat()}>{value=><span class="min-w-0 whitespace-pre-wrap [overflow-wrap:anywhere]">{value}</span>}</For>
      </span>
    }</Show>
    <Show when={props.object.squareRoot}>{text=>
      <span class="inline-flex max-w-full items-start font-serif align-middle" aria-label={`제곱근 ${text()}`}>
        <span aria-hidden="true">√</span><span class="border-t border-current px-0.5">{text()}</span>
      </span>
    }</Show>
    <Show when={props.object.nestedMath}>{math=>
      <span role="math" aria-label={`${math().kind==='root_fraction'?'분수의 제곱근':math().kind==='fraction_root_numerator'?'분자의 제곱근을 포함한 분수':'분모의 제곱근을 포함한 분수'}, 분자 ${math().numerator}, 분모 ${math().denominator}`} class="inline-flex max-w-full items-start align-middle font-serif">
        <Show when={math().kind==='root_fraction'}><span aria-hidden="true">√</span></Show>
        <span class="inline-grid max-w-full grid-rows-2 text-center" classList={{'border-t border-current':math().kind==='root_fraction'}}>
          <span class="border-b border-current px-1"><Show when={math().kind==='fraction_root_numerator'}><span aria-hidden="true">√</span></Show><span classList={{'border-t border-current':math().kind==='fraction_root_numerator'}}>{math().numerator}</span></span>
          <span class="px-1"><Show when={math().kind==='fraction_root_denominator'}><span aria-hidden="true">√</span></Show><span classList={{'border-t border-current':math().kind==='fraction_root_denominator'}}>{math().denominator}</span></span>
        </span>
      </span>
    }</Show>
    <Show when={props.object.text}>{text=><span classList={{'font-serif':props.object.kind==='math','block whitespace-pre-wrap':['toc','figure_list','table_list'].includes(props.object.kind)}}>{text()}</span>}</Show>
    <Show when={props.object.chartValueReadOnlyReason === 'internalSeriesReferences'}>
      <span class="block text-xs text-slate-600">{t('docxInternalChartSeriesReadOnly')}</span>
    </Show>
    <Show when={props.object.embedded}>{embedded=>
      <span class="block min-w-0" data-docx-embedded>
        <Show when={embedded().raster}>
          <img class="mb-1 block max-h-32 max-w-full object-contain" loading="lazy"
            src={scopedDocumentURL(`/api/docx/picture?id=${encodeURIComponent(props.runID)}`)} alt="문서에 저장된 개체 미리보기"/>
        </Show>
        <span class="block break-all">{embedded().name ?? embedded().program ?? (embedded().kind==='link'?'연결된 개체':'OLE 개체')}</span>
        <Show when={embedded().kind==='package' && embedded().format && embedded().name} fallback={<span class="block text-xs text-slate-600">
          {embedded().kind==='link'?'외부 링크는 열지 않습니다.':'원본 개체는 별도 로컬 앱에서 확인하세요.'}
        </span>}>
          <span class="block text-xs text-slate-600">{embedded().format==='docx'?'Writer 또는 Word':embedded().format==='xlsx'?'Calc 또는 Excel':'Impress 또는 PowerPoint'}에서 사본을 열 수 있습니다.</span>
          <a class={`mt-1 inline-block ${buttonClass}`} href={scopedDocumentURL(`/api/docx/embedded?id=${encodeURIComponent(props.runID)}`)}
            download={embedded().name}>개체 사본 다운로드</a>
        </Show>
      </span>
    }</Show>
    <Show when={props.object.importedShape}>{shape=><ImportedShapeView shape={shape()}/>}</Show>
    <Show when={props.object.shapeGroup}>{group=><ShapeGroupView group={group()}/>}</Show>
    <Show when={props.object.repeatSection}>{repeat=>
      <span role="list" aria-label="반복 항목" class="block">
        <Show when={props.object.label}><span class="block font-medium">{props.object.label}</span></Show>
        <For each={repeat().items}>{item=><span role="listitem" class="block whitespace-pre-wrap">{item || '빈 항목'}</span>}</For>
        <Show when={repeat().truncated}><span class="block text-xs text-slate-600">일부 반복 항목을 표시합니다.</span></Show>
      </span>
    }</Show>
    <Show when={props.object.smartArt}>{diagram=>
      <>
        <SmartArtItems items={smartArtItems(diagram().items, diagram().parents)} label="SmartArt 항목"/>
        <Show when={diagram().truncated}><span class="block text-xs text-slate-600">일부 항목이나 문구만 표시됩니다.</span></Show>
      </>
    }</Show>
  </span>}>
    <Match when={props.object.line}>{line=>{
      const rise=()=>line().heightEmu/line().widthEmu;
      return <span data-docx-line data-docx-opaque contentEditable={false} role="img" aria-label="인라인 선"
        class="relative inline-block max-w-full align-middle" style={{
          width:`${line().widthEmu/9525}px`,'aspect-ratio':`${line().widthEmu}/${line().heightEmu}`,
        }}>
        <span class="absolute top-0 left-0 origin-top-left" aria-hidden="true" style={{
          width:`${Math.hypot(1,rise())*100}%`,transform:`rotate(${Math.atan(rise())}rad)`,
          'border-top':`1pt solid #${line().stroke}`,
        }}/>
      </span>;
    }}</Match>
    <Match when={props.object.rectangle}>{rectangle=>
    <span data-docx-rectangle data-docx-opaque contentEditable={false} role="img" aria-label="인라인 사각형"
      class="inline-block max-w-full align-middle" style={{
        width:`${rectangle().widthEmu/9525}px`,'aspect-ratio':`${rectangle().widthEmu}/${rectangle().heightEmu}`,
        'background-color':`#${rectangle().fill}`,border:`1pt solid #${rectangle().stroke}`,
      }}/>
    }</Match>
  </Switch>;
}

type ShapeGroup=NonNullable<NonNullable<Run['object']>['shapeGroup']>;
const groupMemberLabels:Record<ShapeGroup['members'][number]['kind'],string>={
  group:'하위 그룹',rectangle:'사각형',line:'선',textbox:'텍스트 상자',shape:'도형',picture:'그림',graphic:'그래픽',content:'콘텐츠',
};
const shapeGroupWrapLabels:Record<NonNullable<ShapeGroup['wrap']>,string>={
  wrapNone:'텍스트 감싸기 없음',wrapSquare:'사각형 감싸기',wrapTight:'윤곽선 감싸기',
  wrapThrough:'내부까지 감싸기',wrapTopAndBottom:'위아래 감싸기',
};

type ImportedShape=NonNullable<NonNullable<Run['object']>['importedShape']>;
const anchorOrigins:Record<string,string>={
  column:'단',character:'문자',page:'페이지',paragraph:'문단',line:'줄',margin:'여백',
  leftMargin:'왼쪽 여백',rightMargin:'오른쪽 여백',topMargin:'위쪽 여백',bottomMargin:'아래쪽 여백',
  insideMargin:'안쪽 여백',outsideMargin:'바깥쪽 여백',
};
const anchorAlignment:Record<string,string>={
  left:'왼쪽',right:'오른쪽',top:'위쪽',bottom:'아래쪽',center:'가운데',inside:'안쪽',outside:'바깥쪽',
};
function anchorAxisSummary(origin?:string,value?:string) {
  if(!origin||!value)return '';
  const relative=anchorOrigins[origin]??origin;
  const offset=/^-?\d+$/.test(value)?`${Number((Number(value)/12700).toFixed(2))} pt`:anchorAlignment[value]??value;
  return `${relative} 기준 ${offset}`;
}

function ImportedShapeView(props:{shape:ImportedShape}) {
  const width=()=>props.shape.widthEmu??0,height=()=>props.shape.heightEmu??0;
  const anchor=()=>props.shape.anchor;
  const stroke=()=>props.shape.stroke;
  return <span data-docx-imported-shape class="block min-w-0 text-xs text-slate-600">
    <Show when={props.shape.name}>{name=><span class="block break-words">{name()}</span>}</Show>
    <Show when={width()>0&&height()>0}>
      <span class="block">{Math.round(width()/127)/100} × {Math.round(height()/127)/100} pt</span>
      <Show when={stroke()}>{color=>
        <span role="img" aria-label="원본 선 도형" class="relative my-1 block max-w-full overflow-hidden"
          style={{width:`${width()/9525}px`,'aspect-ratio':`${width()}/${height()}`}}>
          <span aria-hidden="true" class="absolute top-0 left-0 origin-top-left"
            style={{width:`${Math.hypot(1,height()/width())*100}%`,transform:`rotate(${Math.atan(height()/width())}rad)`,'border-top':`1pt solid #${color()}`}}/>
        </span>
      }</Show>
    </Show>
    <Show when={anchor()}>{data=>
      <span class="block">
        문단에 고정
        <Show when={data().wrap}>{wrap=>` · ${shapeGroupWrapLabels[wrap()]}`}</Show>
        <Show when={anchorAxisSummary(data().horizontalFrom,data().horizontal)}>{position=><span class="block">가로 {position()}</span>}</Show>
        <Show when={anchorAxisSummary(data().verticalFrom,data().vertical)}>{position=><span class="block">세로 {position()}</span>}</Show>
      </span>
    }</Show>
    <Show when={props.shape.fallback}><span class="block">대체 표현 포함</span></Show>
  </span>;
}

function ShapeGroupView(props:{group:ShapeGroup}) {
  const outlines=createMemo(()=>{
    const {childSpace:space,members}=props.group;
    if(!space||space.width<=0||space.height<=0)return [];
    return members.flatMap(({bounds,depth},index)=>{
      if(!bounds||depth!==0||bounds.width<=0||bounds.height<=0)return [];
      const x=bounds.x-space.x,y=bounds.y-space.y;
      if(x<0||y<0||x+bounds.width>space.width||y+bounds.height>space.height)return [];
      return [{index,left:x/space.width*100,top:y/space.height*100,
        width:bounds.width/space.width*100,height:bounds.height/space.height*100}];
    });
  });
  return <span data-docx-shape-group class="block min-w-0">
    <span class="block text-xs text-slate-600">
      {props.group.placement==='inline'?'텍스트 줄 안':'문단에 고정'}
      <Show when={props.group.wrap}>{wrap=>` · ${shapeGroupWrapLabels[wrap()]}`}</Show>
      <Show when={props.group.fallback}> · 대체 표현 포함</Show>
    </span>
    <Show when={outlines().length>0}>
      <span role="img" aria-label="그룹의 회전 적용 전 상대 좌표"
        class="relative my-1 block h-24 w-56 max-w-full overflow-hidden rounded border border-slate-300 bg-white">
        <For each={outlines()}>{outline=><span aria-hidden="true"
          class="absolute overflow-hidden border border-teal-700 bg-teal-50/30 px-0.5 text-xs text-teal-900"
          style={{left:`${outline.left}%`,top:`${outline.top}%`,width:`${outline.width}%`,height:`${outline.height}%`}}>
          {outline.index+1}
        </span>}</For>
      </span>
    </Show>
    <Show when={props.group.members.length>0}>
      <span role="list" aria-label="그룹 하위 개체" class="block">
        <For each={props.group.members}>{(member,index)=>
          <span role="listitem" class="block [overflow-wrap:anywhere]" style={{'padding-inline-start':`${member.depth*0.75}rem`}}>
            {index()+1}. {groupMemberLabels[member.kind]}
            <Show when={member.name}>{name=>` · ${name()}`}</Show>
            <Show when={member.text}>{value=><span class="block whitespace-pre-wrap">{value()}</span>}</Show>
          </span>
        }</For>
      </span>
    </Show>
    <Show when={props.group.truncated}><span class="block text-xs text-slate-600">일부 하위 개체만 표시됩니다.</span></Show>
  </span>;
}

export function DocumentShapeToolbar(props:{
  snapshot?:Snapshot;target?:Paragraph;pending:boolean;disabled:boolean;onApply:(operation:ShapeOperation)=>boolean;
}) {
  const [id,setID]=createSignal(''),[error,setError]=createSignal('');
  const rectangles=createMemo(()=>props.snapshot?.blocks.flatMap(block=>block.type==='paragraph'
    ?block.paragraph.runs.filter(run=>run.object?.editable&&run.object.rectangle):[]).slice(0,200)??[]);
  const selected=()=>rectangles().find(run=>run.id===id())??rectangles()[0];
  const [lineID,setLineID]=createSignal('');
  const lines=createMemo(()=>props.snapshot?.blocks.flatMap(block=>block.type==='paragraph'
    ?block.paragraph.runs.filter(run=>run.object?.editable&&run.object.line):[]).slice(0,200)??[]);
  const selectedLine=()=>lines().find(run=>run.id===lineID())??lines()[0];
  const [anchorID,setAnchorID]=createSignal('');
  const anchors=createMemo(()=>props.snapshot?.blocks.flatMap(block=>block.type==='paragraph'
    ?block.paragraph.runs.filter(run=>run.object?.importedShape?.anchor?.offset):[]).slice(0,200)??[]);
  const selectedAnchor=()=>anchors().find(run=>run.id===anchorID())??anchors()[0];
  const offsetInPoints=(emu:number)=>Number((emu/12700).toFixed(2));
  const changedOffset=(points:number,current:number)=>points===offsetInPoints(current)?current:Math.round(points*12700);

  const disabled=()=>props.disabled||props.pending;
  const moveButton=(run:Run,name:string,direction:'up'|'down')=>{
    const enabled=direction==='up'?run.object?.moveShapeUp:run.object?.moveShapeDown;
    return <Show when={enabled}>
      <button type="button" class={buttonClass} disabled={disabled()} onClick={()=>{
        const type=direction==='up'?'move_shape_up':'move_shape_down';
        const accepted=props.onApply({type,targetId:run.id});
        setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
      }}>{name} {direction==='up'?'위로':'아래로'} 이동</button>
    </Show>;
  };
  return <details class="min-w-0 shrink-0 border-b border-slate-200 bg-stone-50 px-3 text-xs sm:px-6">
    <summary class="min-h-11 cursor-pointer content-center focus-visible:outline-2 focus-visible:outline-teal-700">도형</summary>
    <div class="flex min-w-0 flex-wrap items-center gap-2 pb-2">
      <button type="button" class={buttonClass} disabled={disabled()||!props.target?.structureEditable}
        onClick={()=>{
          const target=props.target;
          if(!target?.structureEditable)return;
          const accepted=props.onApply({type:'insert_rectangle',targetId:target.id});
          setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
        }}>인라인 사각형 삽입</button>
      <form class="flex min-w-0 flex-wrap items-end gap-2" onSubmit={event=>{
        event.preventDefault();
        const target=props.target;
        if(disabled()||!target?.structureEditable)return;
        const inputs=event.currentTarget.elements;
        const widthEmu=Math.round((inputs.namedItem('lineWidth') as HTMLInputElement).valueAsNumber*12700);
        const heightEmu=Math.round((inputs.namedItem('lineHeight') as HTMLInputElement).valueAsNumber*12700);
        if(![widthEmu,heightEmu].every(size=>Number.isFinite(size)&&size>=12700&&size<=18288000))return;
        const accepted=props.onApply({type:'insert_line',targetId:target.id,lineSize:{widthEmu,heightEmu}});
        setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
      }}>
        <label class="flex flex-col gap-1">선 너비 (pt)
          <input name="lineWidth" type="number" min="1" max="1440" step="any" required value="120"
            class="min-h-11 w-24 rounded border border-slate-300 px-2" disabled={disabled()||!props.target?.structureEditable}/>
        </label>
        <label class="flex flex-col gap-1">선 높이 (pt)
          <input name="lineHeight" type="number" min="1" max="1440" step="any" required value="36"
            class="min-h-11 w-24 rounded border border-slate-300 px-2" disabled={disabled()||!props.target?.structureEditable}/>
        </label>
        <button type="submit" class={buttonClass} disabled={disabled()||!props.target?.structureEditable}>인라인 선 삽입</button>
      </form>
      <Show when={anchors().length}>
        <select aria-label="배치할 부동 도형" class="editor-select min-h-11" disabled={disabled()}
          value={selectedAnchor()?.id??''} onChange={event=>setAnchorID(event.currentTarget.value)}>
          <For each={anchors()}>{(run,index)=><option value={run.id}>
            {run.object?.importedShape?.name||`부동 도형 ${index()+1}`}
          </option>}</For>
        </select>
        <Show when={selectedAnchor()} keyed>{run=>{
          const anchor=()=>run.object?.importedShape?.anchor;
          return <Show when={anchor()?.offset}>{offset=>
            <form class="flex flex-wrap items-end gap-2" onSubmit={event=>{
              event.preventDefault();
              const limits=anchor()?.limit;
              if(!limits||disabled())return;
              const fields=event.currentTarget.elements;
              const horizontalEmu=changedOffset((fields.namedItem('shapeHorizontal') as HTMLInputElement).valueAsNumber,offset().horizontalEmu);
              const verticalEmu=changedOffset((fields.namedItem('shapeVertical') as HTMLInputElement).valueAsNumber,offset().verticalEmu);
              if(![horizontalEmu,verticalEmu].every(Number.isInteger)||horizontalEmu<0||verticalEmu<0||
                horizontalEmu>limits.horizontalEmu||verticalEmu>limits.verticalEmu||
                horizontalEmu===offset().horizontalEmu&&verticalEmu===offset().verticalEmu)return;
              const accepted=props.onApply({type:'update_shape_anchor',targetId:run.id,shapeAnchor:{horizontalEmu,verticalEmu}});
              setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
            }}>
              <label class="flex flex-col gap-1">단 왼쪽에서 거리 (pt)
                <input name="shapeHorizontal" type="number" min="0" step="any" required class="editor-select min-h-11 w-24"
                  max={Math.max(offsetInPoints(offset().horizontalEmu),(anchor()?.limit?.horizontalEmu??0)/12700)}
                  value={offsetInPoints(offset().horizontalEmu)} disabled={disabled()}/>
              </label>
              <label class="flex flex-col gap-1">문단 시작점 아래 거리 (pt)
                <input name="shapeVertical" type="number" min="0" step="any" required class="editor-select min-h-11 w-24"
                  max={Math.max(offsetInPoints(offset().verticalEmu),(anchor()?.limit?.verticalEmu??0)/12700)}
                  value={offsetInPoints(offset().verticalEmu)} disabled={disabled()}/>
              </label>
              <button type="submit" class={buttonClass} disabled={disabled()}>도형 배치 적용</button>
            </form>
          }</Show>;
        }}</Show>
      </Show>
      <Show when={lines().length}>
        <select aria-label="편집할 선" class="editor-select min-h-11" disabled={disabled()} value={selectedLine()?.id??''}
          onChange={event=>{setLineID(event.currentTarget.value);setError('');}}>
          <For each={lines()}>{(run,index)=><option value={run.id}>선 {index()+1}</option>}</For>
        </select>
        <Show when={selectedLine()} keyed>{run=>
          <Show when={run.object?.line}>{line=>
            <form class="flex min-w-0 flex-wrap items-end gap-2" onSubmit={event=>{
              event.preventDefault();
              if(disabled())return;
              const inputs=event.currentTarget.elements,current=line();
              const width=(inputs.namedItem('resizeLineWidth') as HTMLInputElement).valueAsNumber;
              const height=(inputs.namedItem('resizeLineHeight') as HTMLInputElement).valueAsNumber;
              const widthEmu=width===Number((current.widthEmu/12700).toFixed(2))?current.widthEmu:Math.round(width*12700);
              const heightEmu=height===Number((current.heightEmu/12700).toFixed(2))?current.heightEmu:Math.round(height*12700);
              if(![widthEmu,heightEmu].every(size=>Number.isFinite(size)&&size>=12700&&size<=18288000)||widthEmu===current.widthEmu&&heightEmu===current.heightEmu)return;
              const accepted=props.onApply({type:'resize_line',targetId:run.id,lineSize:{widthEmu,heightEmu}});
              setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
            }}>
              <label class="flex flex-col gap-1">기존 선 너비 (pt)
                <input name="resizeLineWidth" type="number" min="1" max="1440" step="any" required disabled={disabled()} value={(line().widthEmu/12700).toFixed(2)} class="min-h-11 w-24 rounded border border-slate-300 px-2"/>
              </label>
              <label class="flex flex-col gap-1">기존 선 높이 (pt)
                <input name="resizeLineHeight" type="number" min="1" max="1440" step="any" required disabled={disabled()} value={(line().heightEmu/12700).toFixed(2)} class="min-h-11 w-24 rounded border border-slate-300 px-2"/>
              </label>
              <button type="submit" class={buttonClass} disabled={disabled()}>선 크기 적용</button>
              <Show when={run.object?.deleteEditable}>
                <button type="button" class={buttonClass} disabled={disabled()} onClick={()=>{
                  const accepted=props.onApply({type:'delete_line',targetId:run.id});
                  setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
                }}>선 삭제</button>
              </Show>
              {moveButton(run,'선','up')}
              {moveButton(run,'선','down')}
            </form>
          }</Show>
        }</Show>
      </Show>
      <Show when={rectangles().length}>
        <select aria-label="편집할 사각형" class="editor-select min-h-11" value={selected()?.id??''}
          disabled={disabled()} onChange={event=>{setID(event.currentTarget.value);setError('');}}>
          <For each={rectangles()}>{(run,index)=><option value={run.id}>사각형 {index()+1}</option>}</For>
        </select>
        <Show when={selected()} keyed>{run=>
          <>
          <form class="flex min-w-0 flex-wrap items-end gap-2" onSubmit={event=>{
            event.preventDefault();
            if(disabled())return;
            const rectangle=run.object?.rectangle;
            if(!rectangle)return;
            const inputs=event.currentTarget.elements;
            const readColor=(name:string)=>(inputs.namedItem(name) as HTMLInputElement).value.slice(1).toUpperCase();
            const fill=readColor('fill'),stroke=readColor('stroke');
            if(fill===rectangle.fill.toUpperCase()&&stroke===rectangle.stroke.toUpperCase())return;
            const accepted=props.onApply({type:'update_rectangle_colors',targetId:run.id,rectangleColors:{fill,stroke}});
            setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
          }}>
            <label class="flex flex-col gap-1">채우기 색
              <input name="fill" type="color" value={`#${run.object!.rectangle!.fill}`} disabled={disabled()}
                class="min-h-11 w-14 rounded border border-slate-300"/>
            </label>
            <label class="flex flex-col gap-1">테두리 색
              <input name="stroke" type="color" value={`#${run.object!.rectangle!.stroke}`} disabled={disabled()}
                class="min-h-11 w-14 rounded border border-slate-300"/>
            </label>
            <button type="submit" class={buttonClass} disabled={disabled()}>사각형 색 적용</button>
            <button type="button" class={buttonClass} disabled={disabled()} onClick={()=>{
              const accepted=props.onApply({type:'delete_rectangle',targetId:run.id});
              setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
            }}>사각형 삭제</button>
            {moveButton(run,'사각형','up')}
            {moveButton(run,'사각형','down')}
          </form>
          <Show when={run.object?.rectangleResizeEditable && run.object.rectangle}>{rectangle=>
            <form class="flex min-w-0 flex-wrap items-end gap-2" onSubmit={event=>{
              event.preventDefault();
              if(disabled())return;
              const inputs=event.currentTarget.elements;
              const width=(inputs.namedItem('width') as HTMLInputElement).valueAsNumber;
              const height=(inputs.namedItem('height') as HTMLInputElement).valueAsNumber;
              const current=rectangle();
              const widthEmu=width===Number((current.widthEmu/12700).toFixed(2))?current.widthEmu:Math.round(width*12700);
              const heightEmu=height===Number((current.heightEmu/12700).toFixed(2))?current.heightEmu:Math.round(height*12700);
              if(![widthEmu,heightEmu].every(size=>Number.isFinite(size)&&size>=12700&&size<=18288000)||
                widthEmu===current.widthEmu&&heightEmu===current.heightEmu)return;
              const accepted=props.onApply({type:'resize_rectangle',targetId:run.id,rectangleSize:{widthEmu,heightEmu}});
              setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
            }}>
              <label class="flex flex-col gap-1">사각형 너비 (pt)
                <input name="width" type="number" min="1" max="1440" step="any" required disabled={disabled()}
                  value={(rectangle().widthEmu/12700).toFixed(2)} class="min-h-11 w-24 rounded border border-slate-300 px-2"/>
              </label>
              <label class="flex flex-col gap-1">사각형 높이 (pt)
                <input name="height" type="number" min="1" max="1440" step="any" required disabled={disabled()}
                  value={(rectangle().heightEmu/12700).toFixed(2)} class="min-h-11 w-24 rounded border border-slate-300 px-2"/>
              </label>
              <button type="submit" class={buttonClass} disabled={disabled()}>사각형 크기 적용</button>
            </form>
          }</Show>
          </>
        }</Show>
      </Show>
      <Show when={props.pending}><p class="basis-full text-slate-600">저장하거나 실행 취소하세요.</p></Show>
      <Show when={error()}><p role="alert" class="basis-full text-red-700">{error()}</p></Show>
    </div>
  </details>;
}

const emptyMatrix=(rows=2,columns=2):MathMatrix=>Array.from({length:rows},()=>Array.from({length:columns},()=>''));
const matrixPositions=(matrix:MathMatrix)=>matrix.flatMap((row,i)=>row.map((_,j)=>({row:i,column:j,label:`${i+1}행 ${j+1}열`})));
const validMatrixEntry=(value:string)=>Boolean(value.trim())&&utf8Length(value)<=256;

type MathToolbarAction=Exclude<MathOperation['math']['action'],'move_display_up'|'move_display_down'>|'move_display';

export function DocumentMathToolbar(props:{
  snapshot?:Snapshot;target?:Paragraph;pending:boolean;disabled:boolean;onApply:(operation:MathOperation)=>boolean;
}) {
  const [action,setAction]=createSignal<MathToolbarAction>('insert');
  const [id,setID]=createSignal(''),[expression,setExpression]=createSignal(''),[error,setError]=createSignal('');
  const [numerator,setNumerator]=createSignal(''),[denominator,setDenominator]=createSignal('');
  const [matrix,setMatrix]=createSignal<MathMatrix>(emptyMatrix());
  const matrixRows=createMemo(()=>matrix().length),matrixColumns=createMemo(()=>matrix()[0]?.length??2);
  const insertionPositions=createMemo(()=>matrixPositions(emptyMatrix(matrixRows(),matrixColumns())));
  const resizeMatrix=(rows:number,columns:number)=>setMatrix(previous=>emptyMatrix(rows,columns).map((row,i)=>row.map((_,j)=>previous[i]?.[j]??'')));
  const [matrixPosition,setMatrixPosition]=createSignal({row:0,column:0,label:'1행 1열'});
  const [matrixText,setMatrixText]=createSignal('');
  const [axisKind,setAxisKind]=createSignal<'row'|'column'>('row'),[axisMode,setAxisMode]=createSignal<'insert'|'delete'>('insert');
  const [axisIndex,setAxisIndex]=createSignal(1),[axisValues,setAxisValues]=createSignal<string[]>([]);
  const [nestedKind,setNestedKind]=createSignal<'root_fraction'|'fraction_root_numerator'|'fraction_root_denominator'>('root_fraction');
  const [nestedLeaf,setNestedLeaf]=createSignal<'numerator'|'denominator'>('numerator'),[nestedText,setNestedText]=createSignal('');
  const movingDisplay=()=>action()==='move_display';
  const objects=createMemo(()=>{
    const paragraphs=props.snapshot?.blocks.flatMap(block=>block.type==='paragraph'?[block.paragraph]:block.rows.flatMap(row=>row.cells.flatMap(cell=>cell.paragraphs)))??[];
    return paragraphs.flatMap(paragraph=>paragraph.runs.filter(run=>
      run.object?.kind==='math'&&run.object.editable&&
      (movingDisplay()?Boolean(run.object.moveDisplayMathUp||run.object.moveDisplayMathDown):
        action()==='delete'?run.object.deleteEditable===true:
        action()==='edit_matrix_cell'||action()==='edit_matrix_axis'?Boolean(run.object.matrix):
        action()==='edit_nested_leaf'?Boolean(run.object.nestedMath):action()==='replace_root'?Boolean(run.object.squareRoot):action()==='replace_fraction'?Boolean(run.object.fraction):
        !run.object.squareRoot&&!run.object.fraction&&!run.object.matrix&&!run.object.nestedMath))).slice(0,200);
  });
  const selected=()=>objects().find(item=>item.id===id())??(action()==='delete'||movingDisplay()?undefined:objects()[0]);
  const storedNestedText=()=>selected()?.object?.nestedMath?.[nestedLeaf()]??'';
  createEffect(()=>setNestedText(storedNestedText()));
  const axisSize=()=>axisKind()==='row'?(selected()?.object?.matrix?.length??0):(selected()?.object?.matrix?.[0]?.length??0);
  const axisCellCount=()=>axisKind()==='row'?(selected()?.object?.matrix?.[0]?.length??0):(selected()?.object?.matrix?.length??0);
  const axisAllowed=()=>axisMode()==='insert'?axisSize()>=2&&axisSize()<4:axisSize()>2;
  const axisPositions=()=>Array.from({length:axisSize()+(axisMode()==='insert'?1:0)},(_,i)=>i+1);
  const axisExpected=()=>{
    const values=selected()?.object?.matrix??[];
    return axisKind()==='row'?(values[axisIndex()-1]??[]):values.map(row=>row[axisIndex()-1]??'');
  };
  createEffect(()=>{axisCellCount();axisMode();selected();setAxisIndex(1);setAxisValues(Array.from({length:axisCellCount()},()=>''));});
  const storedMatrixText=()=>{
    const {row,column}=matrixPosition();
    return selected()?.object?.matrix?.[row]?.[column]??'';
  };
  createEffect(()=>{
    const kind=action(),math=selected()?.object;
    setExpression(kind==='replace' ? math?.text??'' : kind==='replace_root'?math?.squareRoot??'':'');
    setNumerator(kind==='replace_fraction' ? math?.fraction?.numerator??'' : '');
    setDenominator(kind==='replace_fraction' ? math?.fraction?.denominator??'' : '');
    setMatrix(emptyMatrix());
    setMatrixPosition({row:0,column:0,label:'1행 1열'});
    setError('');
  });
  createEffect(()=>setMatrixText(storedMatrixText()));
  const disabled=()=>props.pending||props.disabled;
  const inserting=()=>action()==='insert'||action()==='insert_fraction'||action()==='insert_root'||action()==='insert_matrix'||action()==='insert_nested';
  const editingRoot=()=>action()==='insert_root'||action()==='replace_root';
  const editingFraction=()=>action()==='insert_fraction'||action()==='replace_fraction'||action()==='insert_nested';
  const editingMatrix=()=>action()==='insert_matrix'||action()==='edit_matrix_cell'||action()==='edit_matrix_axis';
  const targetID=()=>inserting()?props.target?.id:selected()?.id;
  const moveDisplay=(direction:'up'|'down')=>{
    const run=selected();
    if(!run||disabled()||!(direction==='up'?run.object?.moveDisplayMathUp:run.object?.moveDisplayMathDown))return;
    const action=direction==='up'?'move_display_up':'move_display_down';
    const accepted=props.onApply({type:'update_math',targetId:run.id,math:{action}});
    setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
  };
  const apply=()=>{
    const id=targetID();
    const mode=action();
    if(!id||disabled()||mode==='move_display')return;
    let math: MathOperation['math'];
    if (mode==='insert_matrix'){
      if(!matrix().flat().every(validMatrixEntry)){setError('모든 셀에 각각 UTF-8 256바이트 이하로 입력하세요.');return;}
      math={action:mode,matrix:matrix()};
    } else if (mode==='edit_matrix_cell'){
      const {row,column}=matrixPosition(),expectedText=storedMatrixText(),text=matrixText();
      if(!validMatrixEntry(text)||text===expectedText){setError('셀의 새 내용을 UTF-8 256바이트 이하로 입력하세요.');return;}
      math={action:mode,matrixCell:{row:row+1,column:column+1,expectedText,text}};
    } else if (mode==='edit_matrix_axis') {
      const values=axisMode()==='insert'?axisValues():axisExpected();
      if(!axisAllowed()||!axisPositions().includes(axisIndex())||values.length!==axisCellCount()||!values.every(validMatrixEntry)){setError('행렬 크기와 대상 셀을 확인하세요.');return;}
      math={action:mode,matrixAxis:{axis:axisKind(),mode:axisMode(),index:axisIndex(),values}};
    } else if(mode==='insert_nested'){
      if(!numerator().trim()||!denominator().trim()){setError('분자와 분모를 입력하세요.');return;}
      math={action:mode,nested:{kind:nestedKind(),numerator:numerator(),denominator:denominator()}};
    } else if(mode==='edit_nested_leaf'){
      const expectedText=storedNestedText(),text=nestedText();
      if(!text.trim()||text===expectedText){setError('수식의 새 값을 입력하세요.');return;}
      math={action:mode,nestedLeaf:{leaf:nestedLeaf(),expectedText,text}};
    } else if (mode==='insert_fraction'||mode==='replace_fraction') {
      if (!numerator().trim()||!denominator().trim()) {setError('분자와 분모를 입력하세요.');return;}
      math={action:mode,fraction:{numerator:numerator(),denominator:denominator()}};
    } else {
      if(mode!=='delete'&&!expression().trim()){setError('수식 텍스트를 입력하세요.');return;}
      math={action:mode,...(mode==='delete'?{}:{expression:expression()})};
    }
    const accepted=props.onApply({type:'update_math',targetId:id,math});
    setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
    if(accepted){setExpression('');setNumerator('');setDenominator('');setMatrix(emptyMatrix());}
  };
  return <details class="min-w-0 shrink-0 border-b border-slate-200 bg-stone-50 px-3 text-xs sm:px-6">
    <summary class="min-h-11 cursor-pointer content-center focus-visible:outline-2 focus-visible:outline-teal-700">수식</summary>
    <div class="flex max-h-[35dvh] min-w-0 flex-wrap items-center gap-2 overflow-y-auto pb-2">
      <select aria-label="수식 작업" class="editor-select min-h-11" disabled={disabled()} value={action()}
        onChange={event=>{setID('');setAction(event.currentTarget.value as MathToolbarAction);}}>
        <option value="insert">단순 수식 삽입</option><option value="insert_fraction">분수 삽입</option><option value="insert_root">제곱근 삽입</option><option value="insert_matrix">행렬 삽입</option><option value="edit_matrix_cell">행렬 셀 편집</option><option value="edit_matrix_axis">행렬 행·열 편집</option><option value="insert_nested">중첩 수식 삽입</option><option value="edit_nested_leaf">중첩 수식 편집</option><option value="replace_root">제곱근 바꾸기</option><option value="replace_fraction">분수 바꾸기</option><option value="replace">단순 수식 바꾸기</option><option value="delete">수식 전체 삭제</option>
        <option value="move_display">{t('docxDisplayMathMove')}</option>
      </select>
      <Show when={!inserting()}><select aria-label="편집할 수식" class="editor-select min-h-11 max-w-48"
        disabled={disabled()} value={selected()?.id??''} onChange={event=>setID(event.currentTarget.value)}>
        <Show when={action()==='delete'||movingDisplay()||!objects().length}><option value="">{movingDisplay()
          ?t(objects().length?'docxDisplayMathSelect':'docxDisplayMathNoTargets')
          :objects().length?'삭제할 수식 선택':'편집할 수식 없음'}</option></Show>
        <For each={objects()}>{item=><option value={item.id}>{item.object?.matrix?`${item.object.matrix.length}×${item.object.matrix[0]?.length} 행렬 · ${item.object.matrix[0]?.[0]?.slice(0,30)}`:
          item.object?.nestedMath?`중첩 수식 · ${item.object.nestedMath.numerator.slice(0,30)} / ${item.object.nestedMath.denominator.slice(0,30)}`:item.object?.fraction?item.object.fraction.numerator+' / '+item.object.fraction.denominator:item.object?.squareRoot||item.object?.text||'수식'}</option>}</For>
      </select></Show>
      <Show when={!movingDisplay()&&action()!=='delete'&&action()!=='edit_nested_leaf'&&!editingFraction()&&!editingMatrix()}><input type="text" maxlength="256" aria-label={editingRoot()?'피제곱근':'수식 텍스트'} placeholder="x² + y²"
        class="min-h-11 min-w-24 rounded border border-slate-300 px-2" disabled={disabled()} value={expression()}
        onInput={event=>setExpression(event.currentTarget.value)}/></Show>
      <Show when={editingFraction()}>
        <Show when={action()==='insert_nested'}><label class="grid gap-1">중첩 구조<select class="editor-select min-h-11" value={nestedKind()} disabled={disabled()} onChange={event=>setNestedKind(event.currentTarget.value as ReturnType<typeof nestedKind>)}><option value="root_fraction">제곱근 안 분수</option><option value="fraction_root_numerator">제곱근 분자</option><option value="fraction_root_denominator">제곱근 분모</option></select></label></Show>
        <input type="text" maxlength="256" aria-label="분자" placeholder="분자" class="min-h-11 w-24 rounded border border-slate-300 px-2"
          value={numerator()} disabled={disabled()} onInput={event=>setNumerator(event.currentTarget.value)}/>
        <input type="text" maxlength="256" aria-label="분모" placeholder="분모" class="min-h-11 w-24 rounded border border-slate-300 px-2"
          value={denominator()} disabled={disabled()} onInput={event=>setDenominator(event.currentTarget.value)}/>
      </Show>
      <Show when={action()==='edit_nested_leaf'&&selected()}>
        <label class="grid gap-1">중첩 수식 위치<select class="editor-select min-h-11" value={nestedLeaf()} disabled={disabled()} onChange={event=>setNestedLeaf(event.currentTarget.value as 'numerator'|'denominator')}><option value="numerator">분자</option><option value="denominator">분모</option></select></label>
        <label class="grid gap-1">수식 값<input type="text" maxlength="256" value={nestedText()} disabled={disabled()} class="min-h-11 w-32 rounded border border-slate-300 px-2" onInput={event=>setNestedText(event.currentTarget.value)}/></label>
      </Show>
      <Show when={action()==='insert_matrix'}>
        <label class="grid gap-1">행 수<select class="editor-select min-h-11" value={matrixRows()} disabled={disabled()} onChange={event=>resizeMatrix(Number(event.currentTarget.value),matrixColumns())}><For each={[2,3,4]}>{size=><option value={size}>{size}</option>}</For></select></label>
        <label class="grid gap-1">열 수<select class="editor-select min-h-11" value={matrixColumns()} disabled={disabled()} onChange={event=>resizeMatrix(matrixRows(),Number(event.currentTarget.value))}><For each={[2,3,4]}>{size=><option value={size}>{size}</option>}</For></select></label>
        <div role="group" aria-label="행렬 값" style={{'grid-template-columns':`repeat(${matrixColumns()}, minmax(0, 1fr))`}} class="grid max-w-full gap-2">
          <For each={insertionPositions()}>{position=><label class="grid min-w-0 gap-1">{position.label}
            <input type="text" maxlength="256" value={matrix()[position.row]?.[position.column]??''} disabled={disabled()}
              class="min-h-11 w-24 max-w-full rounded border border-slate-300 px-2"
              onInput={event=>{
                const next:MathMatrix=matrix().map(row=>[...row]);
                const row=next[position.row];
                if(!row)return;
                row[position.column]=event.currentTarget.value;
                setMatrix(next);
              }}/>
          </label>}</For>
        </div>
      </Show>
      <Show when={action()==='edit_matrix_cell'&&selected()}>
        <label class="grid gap-1">행렬 셀
          <select class="editor-select min-h-11" value={matrixPosition().label} disabled={disabled()}
            onChange={event=>{
              const position=matrixPositions(selected()?.object?.matrix??[]).find(item=>item.label===event.currentTarget.value);
              if(position)setMatrixPosition(position);
            }}>
            <For each={matrixPositions(selected()?.object?.matrix??[])}>{position=><option value={position.label}>{position.label}</option>}</For>
          </select>
        </label>
        <label class="grid gap-1">셀 내용
          <input type="text" maxlength="256" value={matrixText()} disabled={disabled()}
            class="min-h-11 w-32 max-w-full rounded border border-slate-300 px-2"
            onInput={event=>setMatrixText(event.currentTarget.value)}/>
        </label>
      </Show>
      <Show when={action()==='edit_matrix_axis'&&selected()}>
        <label class="grid gap-1">편집 단위<select class="editor-select min-h-11" value={axisKind()} disabled={disabled()} onChange={event=>setAxisKind(event.currentTarget.value as 'row'|'column')}><option value="row">행</option><option value="column">열</option></select></label>
        <label class="grid gap-1">구조 작업<select class="editor-select min-h-11" value={axisMode()} disabled={disabled()} onChange={event=>setAxisMode(event.currentTarget.value as 'insert'|'delete')}><option value="insert">삽입</option><option value="delete">삭제</option></select></label>
        <label class="grid gap-1">위치<select class="editor-select min-h-11" value={axisIndex()} disabled={disabled()||!axisAllowed()} onChange={event=>setAxisIndex(Number(event.currentTarget.value))}><For each={axisPositions()}>{index=><option value={index}>{index}</option>}</For></select></label>
        <Show when={axisAllowed()} fallback={<p class="text-slate-600">행과 열은 각각 2~4개를 유지해야 합니다.</p>}>
          <Show when={axisMode()==='insert'} fallback={<p>삭제할 셀: {axisExpected().join(', ')}</p>}>
            <For each={Array.from({length:axisCellCount()},(_,i)=>i)}>{index=><label class="grid gap-1">새 셀 {index+1}
              <input type="text" maxlength="256" class="min-h-11 w-24 rounded border border-slate-300 px-2" disabled={disabled()} value={axisValues()[index]??''} onInput={event=>setAxisValues(values=>values.map((value,i)=>i===index?event.currentTarget.value:value))}/>
            </label>}</For>
          </Show>
        </Show>
      </Show>
      <Show when={movingDisplay()} fallback={<button type="button" class={buttonClass} disabled={disabled()||!targetID()} onClick={apply}>수식 적용</button>}>
        <button type="button" class={buttonClass} disabled={disabled()||!selected()?.object?.moveDisplayMathUp}
          onClick={()=>moveDisplay('up')}>{t('docxDisplayMathUp')}</button>
        <button type="button" class={buttonClass} disabled={disabled()||!selected()?.object?.moveDisplayMathDown}
          onClick={()=>moveDisplay('down')}>{t('docxDisplayMathDown')}</button>
      </Show>
      <Show when={props.pending}><p class="basis-full text-slate-600">저장하거나 실행 취소하세요.</p></Show>
      <Show when={error()}><p role="alert" class="basis-full text-red-700">{error()}</p></Show>
    </div>
  </details>;
}
