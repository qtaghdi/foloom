import { createSignal, For, Show } from 'solid-js';
import { buttonClass } from '../ui/editor-chrome';
import { t } from '../i18n';
import type { ControlDateFormat, ObjectTextOperation, Paragraph, ShapeOperation, Snapshot } from './contracts';
import { utf8Length, validChartValue } from './validation';
import { DocumentChartForm } from './document-chart-form';
import { paragraphs } from './paragraphs';

const objectLabels={
  control:{title:'콘텐츠 컨트롤 편집',select:'편집할 콘텐츠 컨트롤',name:'컨트롤',text:'콘텐츠 컨트롤 텍스트'},
  textbox:{title:'텍스트 상자 편집',select:'편집할 텍스트 상자',name:'텍스트 상자',text:'텍스트 상자 내용'},
  chart:{title:'차트 편집',select:'편집할 차트',name:'차트',text:'차트 제목'},
};

export function DocumentObjectTextToolbar(props:{
  snapshot?:Snapshot;
  target?:Paragraph;
  kind:'control'|'textbox'|'chart';
  pending:boolean;
  disabled:boolean;
  onApply:(operation:ObjectTextOperation|Extract<ShapeOperation,{type:'move_shape_up'|'move_shape_down'}>)=>boolean;
}) {
  const [id,setID]=createSignal(''),[error,setError]=createSignal('');
  const [point,setPoint]=createSignal(0),[series,setSeries]=createSignal(0);
  const [chartFormOpened,setChartFormOpened]=createSignal(false);
  const [choiceDraft,setChoiceDraft]=createSignal(''),[initialChoice,setInitialChoice]=createSignal('');
  const [choiceFormOpened,setChoiceFormOpened]=createSignal(false);
  const newChoices=()=>choiceDraft().split(/\r?\n/).map(line=>line.trim()).filter(Boolean);
  const currentChoice=()=>newChoices().includes(initialChoice())?initialChoice():newChoices()[0]??'';
  const labels=()=>objectLabels[props.kind];
  const objects=()=>{
    const snapshot=props.snapshot;
    if(!snapshot)return [];
    const source=props.kind==='chart'
      ? paragraphs(snapshot).map(({paragraph})=>paragraph)
      : snapshot.blocks.flatMap(block=>block.type==='paragraph'?[block.paragraph]:[]);
    return source.flatMap(paragraph=>paragraph.runs.filter(run=>run.object?.kind===props.kind&&
      (run.object.editable||props.kind==='control'&&run.object.controlLock||
        props.kind==='chart'&&(run.object.deleteEditable||run.object.chartValueReadOnlyReason)))).slice(0,200);
  };
  const selected=()=>objects().find(run=>run.id===id());
  const disabled=()=>props.pending||props.disabled;
  const maxBytes=()=>props.kind==='chart'?256:1024;
  const insertable=()=>props.kind==='textbox'||props.kind==='control';
  const insertionLabel=()=>props.kind==='control'?'콘텐츠 컨트롤':'텍스트 상자';
  return <Show when={objects().length||insertable()||props.kind==='chart'}>
    <details class="min-w-0 shrink-0 border-b border-slate-200 bg-stone-50 px-3 text-xs sm:px-6"
      onToggle={event=>{if(props.kind==='chart'&&event.currentTarget.open)setChartFormOpened(true);}}>
      <summary class="min-h-11 cursor-pointer content-center focus-visible:outline-2 focus-visible:outline-teal-700">{labels().title}</summary>
      <div class="flex min-w-0 flex-wrap items-end gap-2 pb-2">
        <Show when={props.kind==='chart'&&chartFormOpened()}>
          <DocumentChartForm target={props.target} disabled={disabled()} onApply={props.onApply}/>
        </Show>
        <Show when={insertable()}>
          <form class="flex basis-full flex-wrap items-end gap-2" onSubmit={event=>{
            event.preventDefault();
            const target=props.target;
            if(disabled()||!target?.structureEditable)return;
            const input=event.currentTarget.elements.namedItem('newObjectText') as HTMLInputElement;
            const text=input.value;
            if(!text.trim()){setError(`${insertionLabel()} 내용을 입력하세요.`);return;}
            if(utf8Length(text)>1024){setError('텍스트를 UTF-8 1 KiB 이하로 줄이세요.');return;}
            const type=props.kind==='control'?'insert_control_text':'insert_textbox';
            const accepted=props.onApply({type,targetId:target.id,expectedText:'',text});
            setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
            if(accepted)input.value='';
          }}>
            <label class="flex min-w-0 flex-col gap-1">새 {insertionLabel()} 내용
              <input name="newObjectText" type="text" maxlength="1024" class="min-h-11 rounded border border-slate-300 px-2"
                disabled={disabled()||!props.target?.structureEditable}/>
            </label>
            <button type="submit" class={buttonClass} disabled={disabled()||!props.target?.structureEditable}>{insertionLabel()} 삽입</button>
          </form>
        </Show>
        <Show when={props.kind==='control'}>
          <form class="flex basis-full flex-wrap items-end gap-2" onSubmit={event=>{
            event.preventDefault();
            const target=props.target;
            if(disabled()||!target?.structureEditable)return;
            const input=event.currentTarget.elements.namedItem('newControlDate') as HTMLInputElement;
            if(!input.value||!input.checkValidity())return;
            const controlDateFormat=new FormData(event.currentTarget).get('controlDateFormat') as ControlDateFormat;
            const accepted=props.onApply({type:'insert_control_date',targetId:target.id,expectedText:'',text:input.value,
              ...(controlDateFormat==='yyyy-MM-dd'?{}:{controlDateFormat})});
            setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
            if(accepted)input.value='';
          }}>
            <label class="flex min-w-0 flex-col gap-1">새 날짜 콘텐츠 컨트롤
              <input name="newControlDate" type="date" min="0001-01-01" max="9999-12-31" required
                class="min-h-11 rounded border border-slate-300 px-2" disabled={disabled()||!props.target?.structureEditable}/>
            </label>
            <label class="flex min-w-0 flex-col gap-1">날짜 표시 형식
              <select name="controlDateFormat" class="editor-select min-h-11" disabled={disabled()||!props.target?.structureEditable}>
                <option value="yyyy-MM-dd">2028-02-29</option>
                <option value="yyyy.MM.dd">2028.02.29</option>
                <option value="MM/dd/yyyy">02/29/2028</option>
              </select>
            </label>
            <button type="submit" class={buttonClass} disabled={disabled()||!props.target?.structureEditable}>날짜 컨트롤 삽입</button>
          </form>
        </Show>
        <Show when={props.kind==='control'}>
          <button type="button" class={buttonClass} aria-expanded={choiceFormOpened()} disabled={disabled()||!props.target?.structureEditable} onClick={()=>setChoiceFormOpened(!choiceFormOpened())}>새 드롭다운</button>
          <Show when={choiceFormOpened()}>
          <form class="flex basis-full flex-wrap items-end gap-2" onSubmit={event=>{
            event.preventDefault();
            const target=props.target,options=newChoices(),text=currentChoice();
            if(disabled()||!target?.structureEditable)return;
            if(options.length<2||options.length>32||new Set(options).size!==options.length||options.some(value=>utf8Length(value)>256)){
              setError('서로 다른 항목을 2~32개 입력하세요. 각 항목은 UTF-8 256바이트 이하입니다.');return;
            }
            const accepted=props.onApply({type:'insert_control_choice',targetId:target.id,expectedText:'',text,choiceOptions:options.map(label=>({label,value:label}))});
            setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
            if(accepted){setChoiceDraft('');setInitialChoice('');setChoiceFormOpened(false);}
          }}>
            <label class="flex min-w-0 flex-col gap-1">새 드롭다운 항목 (줄마다 하나)
              <textarea name="newControlChoices" rows="3" maxlength="8192" class="min-h-11 max-w-full rounded border border-slate-300 px-2 py-1" value={choiceDraft()} onInput={event=>setChoiceDraft(event.currentTarget.value)} disabled={disabled()||!props.target?.structureEditable}/>
            </label>
            <label class="flex min-w-0 flex-col gap-1">초기 선택
              <select name="initialControlChoice" class="editor-select min-h-11 max-w-48" value={currentChoice()} onChange={event=>setInitialChoice(event.currentTarget.value)} disabled={disabled()||!props.target?.structureEditable}>
                <For each={newChoices()}>{option=><option value={option}>{option}</option>}</For>
              </select>
            </label>
            <button type="submit" class={buttonClass} disabled={disabled()||!props.target?.structureEditable}>드롭다운 삽입</button>
          </form>
          </Show>
        </Show>
        <Show when={props.kind==='control'&&props.target?.checkboxInsertable}>
          <form class="flex basis-full flex-wrap items-end gap-2" onSubmit={event=>{
            event.preventDefault();
            if(disabled()||!props.target?.checkboxInsertable)return;
            const fields=event.currentTarget.elements;
            const label=(fields.namedItem('checkboxLabel') as HTMLInputElement).value.trim();
            const checked=(fields.namedItem('checkboxInitial') as HTMLInputElement).checked;
            if(utf8Length(label)>160){setError('확인란 이름은 UTF-8 160바이트까지 입력할 수 있습니다.');return;}
            const accepted=props.onApply({type:'insert_control_checkbox',targetId:props.target.id,checkbox:{checked,label}});
            setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
          }}>
            <label class="flex min-w-0 flex-col gap-1">확인란 이름
              <input name="checkboxLabel" type="text" maxlength="160" disabled={disabled()}
                class="min-h-11 rounded border border-slate-300 px-2"/>
            </label>
            <label class="flex min-h-11 items-center gap-2">
              <input name="checkboxInitial" type="checkbox" disabled={disabled()}/>처음부터 선택
            </label>
            <button type="submit" class={buttonClass} disabled={disabled()}>확인란 삽입</button>
          </form>
        </Show>
        <Show when={objects().length}>
        <select aria-label={labels().select} class="editor-select min-h-11 max-w-56"
          value={selected()?.id??''} disabled={disabled()} onChange={event=>{setID(event.currentTarget.value);setPoint(0);setSeries(0);setError('');}}>
          <option value="">{labels().name} 선택</option>
          <For each={objects()}>{(run,index)=>
            <option value={run.id}>{index()+1}. {run.object?.label||run.object?.text?.slice(0,60)||`빈 ${labels().name}`}</option>
          }</For>
        </select>
        <Show when={selected()} keyed>{run=>
          <>
          <Show when={run.object?.boundControl}>
            <p class="basis-full text-slate-600">{t('docxBoundControlValue')}</p>
          </Show>
          <Show when={run.object?.controlLock}>{lock=>
            <p class="basis-full text-slate-600">{t(lock()==='sdtLocked'?'docxControlRemoveLocked':
              lock()==='contentLocked'?'docxControlContentsLocked':'docxControlContentsAndRemoveLocked')}</p>
          }</Show>
          <Show when={run.object?.checkbox!==undefined}>
            <form class="flex flex-wrap items-end gap-2" onSubmit={event=>{
              event.preventDefault();
              const expected=run.object?.checkbox;
              if(disabled()||expected===undefined)return;
              const checked=(event.currentTarget.elements.namedItem('checkboxValue') as HTMLInputElement).checked;
              if(checked===expected)return;
              const accepted=props.onApply({type:'update_control_checkbox',targetId:run.id,checkbox:{expected,checked}});
              setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
            }}>
              <label class="flex min-h-11 items-center gap-2">
                <input name="checkboxValue" type="checkbox" checked={run.object?.checkbox} disabled={disabled()}/>확인란 선택
              </label>
              <button type="submit" class={buttonClass} disabled={disabled()}>확인란 상태 적용</button>
            </form>
          </Show>
          <Show when={run.object?.dateControl}>{date=>
            <form class="flex flex-wrap items-end gap-2" onSubmit={event=>{
              event.preventDefault();
              if(disabled())return;
              const text=(event.currentTarget.elements.namedItem('controlDate') as HTMLInputElement).value;
              if(!text||text===date().value)return;
              const accepted=props.onApply({type:'update_control_date',targetId:run.id,expectedText:date().value,text});
              setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
            }}>
              <label class="flex min-w-0 flex-col gap-1">콘텐츠 컨트롤 날짜
                <input name="controlDate" type="date" min="0001-01-01" max="9999-12-31" required
                  value={date().value} disabled={disabled()} class="min-h-11 rounded border border-slate-300 px-2"/>
              </label>
              <p class="text-slate-600">표시 형식 {date().format}</p>
              <button type="submit" class={buttonClass} disabled={disabled()}>날짜 적용</button>
            </form>
          }</Show>
          <Show when={run.object?.choiceControl}>{choice=>
            <form class="flex flex-wrap items-end gap-2" onSubmit={event=>{
              event.preventDefault();
              if(disabled())return;
              const text=(event.currentTarget.elements.namedItem('controlChoice') as HTMLSelectElement).value;
              if(text===choice().value||!choice().options.includes(text))return;
              const accepted=props.onApply({type:'update_control_choice',targetId:run.id,expectedText:choice().value,text});
              setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
            }}>
              <label class="flex min-w-0 flex-col gap-1">
                <span id="docx-control-choice-label">{t('docxControlChoiceField')}</span>
                <select name="controlChoice" aria-labelledby="docx-control-choice-label" class="editor-select min-h-11 max-w-56"
                  value={choice().value} disabled={disabled()}>
                  <For each={choice().options}>{option=><option value={option} selected={option===choice().value}>{option}</option>}</For>
                </select>
              </label>
              <button type="submit" class={buttonClass} disabled={disabled()}>선택 적용</button>
            </form>
          }</Show>
          <Show when={run.object?.editable&&!run.object.dateControl&&!run.object.choiceControl&&run.object.checkbox===undefined}>
          <form class="flex flex-wrap items-end gap-2" onSubmit={event=>{
            event.preventDefault();
            if (disabled()) return;
            const input=event.currentTarget.elements.namedItem('objectText') as HTMLInputElement;
            const text=input.value,expectedText=run.object?.text??'';
            if(text===expectedText)return;
            if(props.kind==='chart'&&!text.trim()){setError('차트 제목을 입력하세요.');return;}
            if(utf8Length(text)>maxBytes()){setError(`텍스트를 UTF-8 ${maxBytes()}바이트 이하로 줄이세요.`);return;}
            const type=props.kind==='chart'?'update_chart_title':props.kind==='control'?'update_control_text':'update_textbox_text';
            const accepted=props.onApply({type,targetId:run.id,expectedText,text});
            setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
          }}>
            <label class="flex min-w-0 flex-col gap-1">{labels().text}
              <input name="objectText" type="text" maxlength={maxBytes()} value={run.object?.text??''} disabled={disabled()}
                class="min-h-11 rounded border border-slate-300 px-2"/>
            </label>
            <button type="submit" class={buttonClass} disabled={disabled()}>{props.kind==='chart'?'차트 제목 적용':`${labels().name} 내용 적용`}</button>
          </form>
          </Show>
          <Show when={run.object?.textBoxSize}>{size=>
            <form class="flex flex-wrap items-end gap-2" onSubmit={event=>{
              event.preventDefault();
              if(disabled())return;
              const inputs=event.currentTarget.elements;
              const widthEmu=Math.round((inputs.namedItem('textBoxWidth') as HTMLInputElement).valueAsNumber*12700);
              const heightEmu=Math.round((inputs.namedItem('textBoxHeight') as HTMLInputElement).valueAsNumber*12700);
              if(![widthEmu,heightEmu].every(value=>Number.isFinite(value)&&value>=12700&&value<=18288000)
                ||widthEmu===size().widthEmu&&heightEmu===size().heightEmu)return;
              const accepted=props.onApply({type:'resize_textbox',targetId:run.id,textBoxSize:{widthEmu,heightEmu}});
              setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
            }}>
              <label class="flex min-w-0 flex-col gap-1">{t('docxTextBoxWidth')}
                <input name="textBoxWidth" type="number" min="1" max="1440" step="any" required
                  value={Number((size().widthEmu/12700).toFixed(5))} disabled={disabled()}
                  class="min-h-11 w-24 rounded border border-slate-300 px-2"/>
              </label>
              <label class="flex min-w-0 flex-col gap-1">{t('docxTextBoxHeight')}
                <input name="textBoxHeight" type="number" min="1" max="1440" step="any" required
                  value={Number((size().heightEmu/12700).toFixed(5))} disabled={disabled()}
                  class="min-h-11 w-24 rounded border border-slate-300 px-2"/>
              </label>
              <button type="submit" class={buttonClass} disabled={disabled()}>{t('docxTextBoxApplySize')}</button>
              <span class="basis-full text-slate-600">{t('docxTextBoxFixedSizeHint')}</span>
            </form>
          }</Show>
          <Show when={props.kind==='textbox'&&(run.object?.moveShapeUp||run.object?.moveShapeDown)}>
            <For each={([
              {type:'move_shape_up',enabled:run.object?.moveShapeUp,label:'docxTextBoxMoveUp'},
              {type:'move_shape_down',enabled:run.object?.moveShapeDown,label:'docxTextBoxMoveDown'},
            ] as const)}>{action=>
              <button type="button" class={buttonClass} disabled={disabled()||!action.enabled} onClick={()=>{
                const accepted=props.onApply({type:action.type,targetId:run.id});
                setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
              }}>{t(action.label)}</button>
            }</For>
          </Show>
          <Show when={props.kind==='textbox'&&run.object?.deleteEditable}>
            <button type="button" class={buttonClass} disabled={disabled()} onClick={()=>{
              const accepted=props.onApply({type:'delete_textbox',targetId:run.id});
              setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
            }}>{t('docxTextBoxDelete')}</button>
          </Show>
          <Show when={run.object?.chartFrame}>{frame=>
            <form class="flex flex-wrap items-end gap-2" onSubmit={event=>{
              event.preventDefault();
              if(disabled())return;
              const input=event.currentTarget.elements.namedItem('chartWidth') as HTMLInputElement;
              if(input.value===(frame().widthEmu/12700).toFixed(2))return;
              const chartWidthEmu=Math.round(input.valueAsNumber*12700);
              if(!Number.isFinite(chartWidthEmu)||chartWidthEmu<9525||chartWidthEmu>(frame().maxWidthEmu??18288000)||
                chartWidthEmu===frame().widthEmu)return;
              const accepted=props.onApply({type:'resize_chart',targetId:run.id,chartWidthEmu});
              setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
            }}>
              <label class="flex min-w-0 flex-col gap-1">차트 너비 (pt)
                <input name="chartWidth" type="number" min=".75" max={(frame().maxWidthEmu??18288000)/12700} step="any" required
                  value={(frame().widthEmu/12700).toFixed(2)} disabled={disabled()}
                  class="min-h-11 w-24 rounded border border-slate-300 px-2"/>
              </label>
              <span class="self-center text-slate-600">현재 높이 {(frame().heightEmu/12700).toFixed(2)} pt</span>
              <button type="submit" class={buttonClass} disabled={disabled()}>차트 비율 유지 크기 변경</button>
            </form>
          }</Show>
          <Show when={run.object?.chartValueReadOnlyReason === 'internalSeriesReferences'}>
            <p role="status" class="basis-full text-slate-600">{t('docxInternalChartSeriesReadOnly')}</p>
          </Show>
          <Show when={run.object?.chartCachedSeries}>{entries=>
            <div class="min-w-0 basis-full rounded border border-slate-200 p-2" aria-label={t('docxChartCachedValues')} role="region">
              <p class="font-medium">{t('docxChartCachedValues')}</p>
              <dl class="mt-1 grid gap-1">
                <For each={entries()}>{(entry,index)=><div class="grid min-w-0 gap-0.5">
                  <dt>{entry.name || t('docxChartSeriesNumber',{count:index()+1})}</dt>
                  <dd class="break-all text-slate-600">{entry.values.join(', ')}</dd>
                </div>}</For>
              </dl>
            </div>
          }</Show>
          <Show when={run.object?.chartSeries?.[series()]?.values??run.object?.chartValues}>{values=>
            <form class="flex flex-wrap items-end gap-2" onSubmit={event=>{
              event.preventDefault();
              if(disabled())return;
              const input=event.currentTarget.elements.namedItem('chartValue') as HTMLInputElement;
              const value=input.value.trim(),index=point(),expectedValue=values()[index];
              if(expectedValue===undefined||value===expectedValue)return;
              if(!validChartValue(value)){
                setError('절댓값이 10¹⁵ 이하인 숫자를 입력하세요.');
                return;
              }
              const chartValue={point:index,expectedValue,value,...(run.object?.chartSeries?{series:series()}:{})};
              const accepted=props.onApply({type:'update_chart_value',targetId:run.id,chartValue});
              setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
            }}>
              <Show when={run.object?.chartSeries}>{entries=>
                <label class="flex min-w-0 flex-col gap-1">편집할 차트 계열
                  <select name="chartSeries" class="editor-select min-h-11 max-w-56" value={series()} disabled={disabled()}
                    onChange={event=>{setSeries(Number(event.currentTarget.value));setPoint(0);setError('');}}>
                    <For each={entries()}>{(entry,index)=><option value={index()}>계열 {index()+1}{entry.name ? ` · ${entry.name}` : ''}</option>}</For>
                  </select>
                </label>
              }</Show>
              <label class="flex min-w-0 flex-col gap-1">편집할 차트 데이터
                <select aria-label="편집할 차트 데이터" class="editor-select min-h-11 max-w-56"
                  value={point()} disabled={disabled()} onChange={event=>{setPoint(Number(event.currentTarget.value));setError('');}}>
                  <For each={values()}>{(value,index)=><option value={index()} selected={point()===index()}>값 {index()+1} · {value}</option>}</For>
                </select>
              </label>
              <Show when={`${run.id}:${series()}:${point()}:${values()[point()]}`} keyed>{(_key)=>
                <label class="flex min-w-0 flex-col gap-1">새 차트 데이터 값
                  <input name="chartValue" type="text" inputmode="decimal" maxlength="64" required
                    value={values()[point()]} disabled={disabled()} class="min-h-11 w-28 rounded border border-slate-300 px-2"/>
                </label>
              }</Show>
              <button type="submit" class={buttonClass} disabled={disabled()}>차트 데이터 값 적용</button>
            </form>
          }</Show>
          <Show when={props.kind==='control'&&run.object?.unwrapEditable}>
            <button type="button" class={buttonClass} disabled={disabled()} onClick={()=>{
              const accepted=props.onApply({type:'unwrap_control',targetId:run.id});
              setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
            }}>내용을 유지하고 컨트롤 제거</button>
          </Show>
          <Show when={props.kind==='chart'&&(run.object?.moveChartUp||run.object?.moveChartDown)}>
            <For each={([
              {type:'move_chart_up',enabled:run.object?.moveChartUp,label:'차트 위로 이동'},
              {type:'move_chart_down',enabled:run.object?.moveChartDown,label:'차트 아래로 이동'},
            ] as const)}>{action=>
              <button type="button" class={buttonClass} disabled={disabled()||!action.enabled} onClick={()=>{
                const accepted=props.onApply({type:action.type,targetId:run.id});
                setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
              }}>{action.label}</button>
            }</For>
          </Show>
          <Show when={props.kind==='chart'&&run.object?.deleteEditable}>
            <button type="button" class={buttonClass} disabled={disabled()} onClick={()=>{
              const accepted=props.onApply({type:'delete_chart',targetId:run.id});
              setError(accepted?'':'다른 초안을 먼저 저장하거나 실행 취소하세요.');
            }}>선택한 차트 제거</button>
          </Show>
          </>
        }</Show>
        </Show>
        <Show when={props.pending}><p class="basis-full text-slate-600">{labels().name} 내용을 저장하거나 실행 취소하세요.</p></Show>
        <Show when={error()}><p role="alert" class="basis-full text-red-700">{error()}</p></Show>
      </div>
    </details>
  </Show>;
}
