import type { Snapshot, ListDefinition, ListLevelLayout, Paragraph } from './contracts';

export function listParagraphGeometry(p: Paragraph, layout: ListLevelLayout | undefined) {
  const paragraph = p.layout;
  // A direct numId applies the numbering-level indent before the paragraph's
  // direct indent. If the style itself supplies numId, its indent can override.
  const indent = p.inheritedListIndent ?? p.directListIndent;
  if (!layout || !p.listLabel || !p.structureEditable || indent?.unsupported || paragraph?.bidi || paragraph?.textDirection && paragraph.textDirection !== 'lrTb' ||
    paragraph?.align && paragraph.align !== 'start' && paragraph.align !== 'justify') return;
  const left = indent?.left ?? layout.left;
  const hanging = indent?.firstLine !== undefined ? -indent.firstLine : indent?.hanging ?? layout.hanging;
  return {...layout, left, hanging};
}

export function newListLevelLayout(level: number): ListLevelLayout {
  const left = 720 + level * 360;
  return {left, hanging: 360, align: 'left', suffix: 'tab', tab: left};
}

const romanDigits = [
  [1000,'M'],[900,'CM'],[500,'D'],[400,'CD'],[100,'C'],[90,'XC'],[50,'L'],
  [40,'XL'],[10,'X'],[9,'IX'],[5,'V'],[4,'IV'],[1,'I'],
] as const;

export function maxListStart(kind?:string):number {
  switch(kind) {
    case 'decimal': return 9999;
    case 'upperLetter': case 'lowerLetter': return 702;
    case 'upperRoman': case 'lowerRoman': return 3999;
    default: return 0;
  }
}

export function formatListNumber(value: number, kind?: string): string | undefined {
  if (kind==='decimal'||kind==='bullet') return String(value);
  if (kind==='upperLetter'||kind==='lowerLetter') {
    if(value<1||value>702)return undefined;
    const base=kind==='upperLetter'?65:97;
    return String.fromCharCode(base+(value-1)%26).repeat(Math.floor((value-1)/26)+1);
  }
  if (kind!=='upperRoman'&&kind!=='lowerRoman'||value<1||value>3999) return undefined;
  let remaining=value, result='';
  for (const [number,symbol] of romanDigits) {
    const count=Math.floor(remaining/number);
    result+=symbol.repeat(count);
    remaining-=number*count;
  }
  return kind==='lowerRoman'?result.toLowerCase():result;
}

// This preview deliberately labels unsupported imported numbering formats.
// The original numbering XML remains authoritative when reopened in Word.
export function previewLists(snapshot: Snapshot, drafts: ListDefinition[] = []): Snapshot {
  const catalog = new Map<string, NonNullable<Snapshot['lists']>[number]['levels']>(
    snapshot.lists?.map(info => [String(info.id), info.levels]),
  );
  for (const d of drafts) {
    if ('sourceId' in d) {
      const source=snapshot.lists?.find(list=>list.id===d.sourceId);
      if (source) catalog.set(d.key,source.levels.map(level=>level.level===(d.level??0)?{...level,start:d.start}:level));
      continue;
    }
    let hierarchy='';
    catalog.set(d.key, Array.from({length:9}, (_,level)=>{
      let text=`%${level+1}.`;
      if (d.kind==='bullet') {
        text=['•','◦','▪'][level%3]!;
      } else if(d.compound) {
        hierarchy+=text;
        text=hierarchy;
      }
      return {level,kind:d.kind,text,start:level===0?d.start??1:1,layout:newListLevelLayout(level)};
    }));
  }
  const counters = new Map<string, Array<number | undefined>>();
  const paragraph = (p: Paragraph): Paragraph => {
    const ref = p.list;
    if (!ref || !ref.id && !ref.key) return {...p,listLabel:undefined,draftListLayout:undefined};
    const id = ref.key ?? String(ref.id), level = ref.level ?? 0;
    const levels = catalog.get(id), definition = levels?.find(l=>l.level===level);
    if (!definition) return {...p,listLabel:undefined,draftListLayout:undefined};
    const values = counters.get(id) ?? [];
    values[level] = values[level]===undefined?Math.max(1,definition.start):values[level]!+1;
    for (const deeper of levels??[]) {
      if (deeper.level>level&&(deeper.restart===undefined||level+1<=deeper.restart)) values[deeper.level]=undefined;
    }
    counters.set(id,values);
    let supported=true;
    const label=definition.text.replace(/%([1-9])/g, (_match,n:string)=>{
      const i=Number(n)-1,d=levels?.find(l=>l.level===i);
      const formatted=formatListNumber(values[i]??Math.max(1,d?.start??1),definition.legal?'decimal':d?.kind);
      if (formatted===undefined) supported=false;
      return formatted??'';
    });
    return {...p,listLabel:supported?label:`[${definition.kind}]`,draftListLayout:ref.key?definition.layout:undefined};
  };
  return {...snapshot,blocks:snapshot.blocks.map(b=>b.type==='paragraph'?{...b,paragraph:paragraph(b.paragraph)}:
    {...b,rows:b.rows.map(r=>({...r,cells:r.cells.map(c=>({...c,paragraphs:c.paragraphs.map(paragraph)}))}))})};
}
