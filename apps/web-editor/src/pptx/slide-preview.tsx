import { createSignal, For, Show } from 'solid-js';
import type { Geometry, SlideObject } from './placement-types';

export type SlideSize = { widthEmu: number; heightEmu: number };

export const placementStyle = (bounds: Geometry, size: SlideSize) => ({
  left: `${100 * bounds.x / size.widthEmu}%`,
  top: `${100 * bounds.y / size.heightEmu}%`,
  width: `${100 * bounds.cx / size.widthEmu}%`,
  height: `${100 * bounds.cy / size.heightEmu}%`,
});

export function previewTextRunNumbers(object: SlideObject): number[] {
  const preview = object.preview;
  if (!preview || preview.kind === 'picture') return [];
  return preview.textRuns?.map(run => run.run) ?? (preview.run ? [preview.run] : []);
}

function croppedPictureStyle(crop?: readonly [number, number, number, number]) {
  if (!crop) return;
  const [left, top, right, bottom] = crop;
  const width = 100000 - left - right;
  const height = 100000 - top - bottom;
  return {
    position: 'absolute' as const,
    width: `${100 * 100000 / width}%`,
    height: `${100 * 100000 / height}%`,
    left: `${-100 * left / width}%`,
    top: `${-100 * top / height}%`,
  };
}

export function PreviewVisual(props: {
  object: SlideObject;
  size: SlideSize;
  text: (run: number) => string;
  picture: (id: number) => string;
  label: string;
  lazy?: boolean;
}) {
  return <Show when={props.object.preview} keyed fallback={<span class="presentation-object-label">{props.label}</span>}>{preview => {
    const transform = preview.rotation ? `rotate(${preview.rotation / 60000}deg)` : undefined;
    if (preview.kind === 'picture') {
      return <Show when={props.picture(props.object.id)} keyed>{url => {
        const [missing, setMissing] = createSignal(false);
        return <Show when={!missing()} fallback={<span class="presentation-object-label">{props.label}</span>}>
          <div class="presentation-picture-frame" style={{ transform }}>
            <img class="presentation-picture" style={croppedPictureStyle(preview.crop)} src={url} alt="" aria-hidden="true"
              draggable={false} loading={props.lazy ? 'lazy' : 'eager'} decoding="async" onError={() => setMissing(true)}/>
          </div>
        </Show>;
      }}</Show>;
    }
    const width = () => props.size.widthEmu;
    const text = preview.text;
    const inlineWidth = (emu: number) => `${100 * emu / width()}cqi`;
    return <div class="presentation-native-shape" data-shape={preview.kind} aria-hidden="true" style={{
      transform,
      'background-color': preview.fill,
      'border-color': preview.stroke,
      'border-width': preview.stroke === 'transparent' ? '0' : inlineWidth(preview.strokeWidth),
      color: preview.textColor,
      'font-family': preview.fontFamily ? `"${preview.fontFamily}", Arial, sans-serif` : undefined,
      'font-size': inlineWidth(text.size * 12700),
      'font-weight': text.bold ? 700 : 400,
      'font-style': text.italic ? 'italic' : 'normal',
    }}>
      <Show when={preview.run || preview.textRuns?.length}>
        <div class="presentation-native-shape-text" style={{
          'padding-left': inlineWidth(preview.insets[0]),
          'padding-top': inlineWidth(preview.insets[1]),
          'padding-right': inlineWidth(preview.insets[2]),
          'padding-bottom': inlineWidth(preview.insets[3]),
          'text-align': preview.horizontal ?? 'start',
          'justify-content': preview.vertical ?? 'start',
          'white-space': preview.noWrap ? 'pre' : 'pre-wrap',
        }}>
          <span><Show when={preview.textRuns} fallback={preview.run ? props.text(preview.run) : ''}>{runs =>
            <For each={runs()}>{run =>
              <span style={{
                color: run.textColor,
                'font-family': `"${run.fontFamily}", Arial, sans-serif`,
                'font-size': inlineWidth(run.text.size * 12700),
                'font-weight': run.text.bold ? 700 : 400,
                'font-style': run.text.italic ? 'italic' : 'normal',
              }}>{props.text(run.run)}</span>
            }</For>
          }</Show></span>
        </div>
      </Show>
    </div>;
  }}</Show>;
}

export function GroupedVisuals(props: {
  objects?: SlideObject[];
  geometry?: (object: SlideObject) => Geometry;
  size: SlideSize;
  text: (run: number) => string;
  picture: (id: number) => string;
  lazy?: boolean;
}) {
  return <For each={props.objects}>{object => {
    const [x, y] = object.groupScale ?? [1, 1];
    return <Show when={object.preview || props.geometry}>
      <div class="presentation-grouped-object" data-bounds-only={!object.preview} aria-hidden="true" style={{
      ...placementStyle(props.geometry?.(object) ?? object.geometry, props.size), 'z-index': object.layer,
    }}>
      <div class="presentation-grouped-visual" style={{
        width: `${100 / x}%`, height: `${100 / y}%`, transform: `scale(${x}, ${y})`,
      }}>
        <PreviewVisual object={object} size={props.size} text={props.text} picture={props.picture}
          label={object.preview ? '' : object.name} lazy={props.lazy}/>
      </div>
    </div></Show>;
  }}</For>;
}

export function SlidePreview(props: {
  size: SlideSize;
  objects: SlideObject[];
  groupedObjects?: SlideObject[];
  text: (run: number) => string;
  picture: (id: number) => string;
  audience?: boolean;
  background?: string;
}) {
  return <Show when={props.audience || props.background || props.groupedObjects?.some(object => object.preview) || props.objects.some(object => object.preview)}>
    <div class="presentation-thumbnail" classList={{ "presentation-audience-slide": props.audience }} style={{ 'background-color': props.background, 'aspect-ratio': `${props.size.widthEmu} / ${props.size.heightEmu}` }} aria-hidden="true">
      <For each={props.objects}>{object => <Show when={object.preview}>
        <div class="presentation-thumbnail-object" data-rotated={Boolean(object.preview?.rotation)} style={{ ...placementStyle(object.geometry, props.size), 'z-index': object.layer }}>
          <PreviewVisual object={object} size={props.size} text={props.text} picture={props.picture} label="" lazy={!props.audience}/>
        </div>
      </Show>}</For>
      <GroupedVisuals objects={props.groupedObjects} size={props.size} text={props.text} picture={props.picture} lazy={!props.audience}/>
    </div>
  </Show>;
}
