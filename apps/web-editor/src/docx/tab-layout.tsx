import { For } from 'solid-js';
import type { TabStop } from './contracts';

// Keep the original tab character in the text tree so selection and clipboard
// offsets stay identical to the authoritative run. Leaders are decoration only.
export function TabText(props:{text:string}) {
 return <For each={props.text.split('\t')}>{(part,index)=><>{index()>0?<span data-docx-tab class="inline-block whitespace-pre" style={{'text-indent':'0',color:'transparent'}}>{'\t'}</span>:null}{part}</>}</For>;
}

function explicitStop(current:number,stops:TabStop[]):TabStop|undefined {
 return stops.find(stop=>stop.align!=='bar'&&stop.align!=='clear'&&stop.position/15>current+0.5);
}

export function tabAdvance(current:number,following:number,decimal:number,stops:TabStop[],defaultTabStop=720):{width:number;leader?:string} {
 const next=explicitStop(current,stops);
 const interval = defaultTabStop / 15;
 const target = next ? next.position / 15 : (Math.floor((current + 0.5) / interval) + 1) * interval;
 const shift=next?.align==='right'?following:next?.align==='center'?following/2:next?.align==='decimal'?decimal:0;
 return {width:Math.max(0,target-current-shift),leader:next?.leader};
}

export function decimalSeparators(locale?:string):{decimal:string;group?:string} {
 const parts=new Intl.NumberFormat(locale).formatToParts(12345.6);
 return {decimal:parts.find(part=>part.type==='decimal')?.value??'.',group:parts.find(part=>part.type==='group')?.value};
}

const digits=/\p{Nd}+/u;
const leadingDigits=/^\p{Nd}+/u;

export function decimalTabOffset(text:string,{decimal,group}:ReturnType<typeof decimalSeparators>):number {
 const firstLine=text.split('\n',1)[0]!;
 const separator=firstLine.indexOf(decimal);
 if(separator>=0)return separator;
 // An integer has an implicit separator after its last digit, before a suffix.
 // Treat grouped digits as one number but stop at standalone group characters.
 const number=digits.exec(firstLine);
 if(!number)return firstLine.length;
 let end=number.index+number[0].length;
 while(group&&firstLine.startsWith(group,end)) {
  const next=leadingDigits.exec(firstLine.slice(end+group.length));
  if(!next)break;
  end+=group.length+next[0].length;
 }
 return end;
}

function decimalWidth(paragraph:HTMLElement,tab:HTMLElement,range:Range,following:number,scale:number,separators:ReturnType<typeof decimalSeparators>):number {
 const text=range.toString();
 let offset=decimalTabOffset(text,separators);
 if(offset===text.length)return following;
 // Offset is measured across the complete field, even when its digits and
 // separator belong to different native DOCX runs.
 const walker=document.createTreeWalker(paragraph,NodeFilter.SHOW_TEXT);
 for(let node=walker.nextNode();node;node=walker.nextNode()) {
  if(tab.contains(node)||!range.intersectsNode(node))continue;
  const length=node.textContent?.length??0;
  if(offset<=length) {
   const prefix=range.cloneRange();prefix.setEnd(node,offset);
   return prefix.getBoundingClientRect().width/scale;
  }
  offset-=length;
 }
 return following;
}

function measureNumberingPrefix(label: HTMLElement, defaultTabStop?: number): (() => void) | undefined {
  const paragraph = label.closest<HTMLElement>('[data-docx-tab-stops]');
  if (!paragraph) return;
  const box = paragraph.getBoundingClientRect();
  const scale = paragraph.offsetWidth ? box.width / paragraph.offsetWidth : 1;
  if (!scale || !Number.isFinite(scale)) return;
  const margin = parseFloat(getComputedStyle(paragraph).marginLeft) || 0;
  const origin = box.left - margin * scale;
  const marker = label.getBoundingClientRect();
  const labelWidth = marker.width / scale;
  const shift = label.dataset.listAlign === 'right' ? labelWidth : label.dataset.listAlign === 'center' ? labelWidth / 2 : 0;
  const gap = paragraph.querySelector<HTMLElement>('[data-docx-numbering-tab]');
  let width = '';
  if (gap) {
    // Exclude any translation from the previous layout pass before applying
    // this pass's shift and choosing the first available numbering stop.
    const prior = parseFloat(label.style.marginRight) || 0;
    const current = (marker.right - origin) / scale - prior - shift;
    const prefixStops: TabStop[] = [{position: margin * 15, align: 'left'}];
    const levelStop = gap.dataset.listStop;
    if (levelStop !== undefined) prefixStops.push({position: Number(levelStop), align: 'left'});
    const stops = JSON.parse(paragraph.dataset.docxTabStops ?? '[]') as TabStop[];
    for (const stop of stops) if (stop.align === 'left' && (!stop.leader || stop.leader === 'none')) prefixStops.push(stop);
    prefixStops.sort((a, b) => a.position - b.position);
    const next = tabAdvance(current, 0, 0, prefixStops, defaultTabStop);
    width = `${Math.min(next.width, Math.max(0, (box.right - origin) / scale - current))}px`;
  }
  return () => {
    label.style.transform = shift ? `translateX(${-shift}px)` : '';
    label.style.marginRight = `${-shift}px`;
    if (gap) gap.style.width = width;
  };
}

export function layoutTabCharacters(editor:HTMLElement, defaultTabStop?: number) {
 const prefixes = [...editor.querySelectorAll<HTMLElement>('[data-docx-list-marker][data-list-align]')];
 // Measure markers together so a long list does not force layout after each row.
 for (const apply of prefixes.map(label => measureNumberingPrefix(label, defaultTabStop))) apply?.();
 let budget=1000;
 let separators:ReturnType<typeof decimalSeparators>|undefined;
 for(const paragraph of editor.querySelectorAll<HTMLElement>('[data-docx-tab-stops]')) {
  let stops:TabStop[];
  try {stops=JSON.parse(paragraph.dataset.docxTabStops??'[]') as TabStop[];}catch{continue;}
  const box=paragraph.getBoundingClientRect(),scale=paragraph.offsetWidth?box.width/paragraph.offsetWidth:1;
  if(!scale||!Number.isFinite(scale))continue;
  const margin=parseFloat(getComputedStyle(paragraph).marginLeft)||0;
  const origin=box.left-margin*scale;
  const tabs=[...paragraph.querySelectorAll<HTMLElement>('[data-docx-tab]')];
  for(let i=0;i<tabs.length&&budget-->0;i++) {
   const tab=tabs[i]!;
   const current=(tab.getBoundingClientRect().left-origin)/scale;
   const range=document.createRange();range.setStartAfter(tab);
   if(tabs[i+1])range.setEndBefore(tabs[i+1]!);else {const last=paragraph.querySelectorAll('[data-docx-run]');const end=last.item(last.length-1);if(!end)continue;range.setEnd(end,end.childNodes.length);}
   const following=range.getBoundingClientRect().width/scale;
   const decimal=explicitStop(current,stops)?.align==='decimal'
    ? decimalWidth(paragraph,tab,range,following,scale,separators??=decimalSeparators(navigator.language))
    : following;
   const result=tabAdvance(current,following,decimal,stops,defaultTabStop);
   tab.style.width=`${Math.min(result.width,Math.max(0,(box.right-origin)/scale-current))}px`;
   tab.style.borderBottom=result.leader==='dot'||result.leader==='middleDot'?'1px dotted currentColor':result.leader==='hyphen'?'1px dashed currentColor':result.leader==='underscore'?'1px solid currentColor':result.leader==='heavy'?'2px solid currentColor':'';
   tab.style.borderBottomColor='var(--docx-tab-leader, #475569)';
  }
  if(budget<=0)break;
 }
}
