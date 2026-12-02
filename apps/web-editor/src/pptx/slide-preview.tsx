import { createSignal, For, Show } from 'solid-js';
import type { Geometry, SlideObject } from './placement-types';

export type SlideSize = { widthEmu: number; heightEmu: number };

export const placementStyle = (bounds: Geometry, size: SlideSize) => ({
  left: `${100 * bounds.x / size.widthEmu}%`,
  top: `${100 * bounds.y / size.heightEmu}%`,
  width: `${100 * bounds.cx / size.widthEmu}%`,
  height: `${100 * bounds.cy / size.heightEmu}%`,
});

export function PreviewVisual(props: {
  object: SlideObject;
  size: SlideSize;
  text: (run: number) => string;
  picture: (id: number) => string;
  label: string;
  lazy?: boolean;
}) {
  return <Show when={props.object.preview} keyed fallback={<span class="presentation-object-label">{props.label}</span>}>{preview => {
    if (preview.kind === 'picture') {
      return <Show when={props.picture(props.object.id)} keyed>{url => {
        const [missing, setMissing] = createSignal(false);
        return <Show when={!missing()} fallback={<span class="presentation-object-label">{props.label}</span>}>
          <img class="presentation-picture" src={url} alt="" aria-hidden="true" draggable={false} loading={props.lazy ? 'lazy' : 'eager'}
            decoding="async" onError={() => setMissing(true)}/>
        </Show>;
      }}</Show>;
    }
    const width = () => props.size.widthEmu;
    const text = preview.text;
    const inlineWidth = (emu: number) => `${100 * emu / width()}cqi`;
    return <div class="presentation-native-shape" data-shape={preview.kind} aria-hidden="true" style={{
      'border-width': preview.kind === 'textBox' ? '0' : inlineWidth(9525),
      'padding-inline': inlineWidth(91440),
      'padding-block': inlineWidth(45720),
      'font-size': inlineWidth(text.size * 12700),
      'font-weight': text.bold ? 700 : 400,
      'font-style': text.italic ? 'italic' : 'normal',
    }}>{props.text(preview.run)}</div>;
  }}</Show>;
}

export function SlidePreview(props: {
  size: SlideSize;
  objects: SlideObject[];
  text: (run: number) => string;
  picture: (id: number) => string;
  audience?: boolean;
  background?: string;
}) {
  return <Show when={props.audience || props.background || props.objects.some(object => object.preview)}>
    <div class="presentation-thumbnail" classList={{ "presentation-audience-slide": props.audience }} style={{ 'background-color': props.background, 'aspect-ratio': `${props.size.widthEmu} / ${props.size.heightEmu}` }} aria-hidden="true">
      <For each={props.objects}>{object => <Show when={object.preview}>
        <div class="presentation-thumbnail-object" style={placementStyle(object.geometry, props.size)}>
          <PreviewVisual object={object} size={props.size} text={props.text} picture={props.picture} label="" lazy={!props.audience}/>
        </div>
      </Show>}</For>
    </div>
  </Show>;
}
