import { createMemo, createSignal, For, Show } from 'solid-js';
import { locale, t } from '../i18n';
import type { Geometry, SlideObject } from './placement-types';
import { GroupedVisuals, placementStyle, PreviewVisual, type SlideSize } from './slide-preview';

export const emuPerMM = 36_000;
export const maxCoordinate = 2_147_483_647;
export const minCoordinate = -2_147_483_648;
const pointerPrecision = emuPerMM / 100;

type Direction = 'move' | 'resize';
type Gesture = {
  object: SlideObject;
  direction: Direction;
  pointer: number;
  startX: number;
  startY: number;
  emuPerPixelX: number;
  emuPerPixelY: number;
  original: Geometry;
};

function adjust(original: Geometry, direction: Direction, dx: number, dy: number): Geometry {
  if (direction === 'move') {
    return {
      ...original,
      x: Math.min(maxCoordinate, Math.max(minCoordinate, original.x + dx)),
      y: Math.min(maxCoordinate, Math.max(minCoordinate, original.y + dy)),
    };
  }
  return {
    ...original,
    cx: Math.min(maxCoordinate, Math.max(1, original.cx + dx)),
    cy: Math.min(maxCoordinate, Math.max(1, original.cy + dy)),
  };
}

function pointerDelta(original: number, pixels: number, scale: number): number {
  if (pixels === 0) return 0;
  return Math.round((original + pixels * scale) / pointerPrecision) * pointerPrecision - original;
}

export function PlacementBoard(props: {
  size: SlideSize;
  objects: SlideObject[];
  groupedObjects?: SlideObject[];
  editable: boolean;
  background?: string;
  selectedID: number | undefined;
  label: (object: SlideObject) => string;
  geometry: (object: SlideObject) => Geometry;
  text: (run: number) => string;
  picture: (id: number) => string;
  onSelect: (id: number) => void;
  onChange: (object: SlideObject, value: Geometry) => void;
}) {
  let canvas!: HTMLDivElement;
  const [gesture, setGesture] = createSignal<Gesture>();
  const [preview, setPreview] = createSignal<Geometry>();
  const numberFormat = () => new Intl.NumberFormat(locale(), { maximumFractionDigits: 1 });
  const sizeLocked = (object: SlideObject) => object.aspectLocked || object.moveOnly;
  const canAdjust = (object: SlideObject, direction: Direction) => props.editable && !(direction === 'resize' && sizeLocked(object));
  const bounds = (object: SlideObject) => gesture()?.object.id === object.id ? preview() ?? props.geometry(object) : props.geometry(object);
  const groups = createMemo(() => new Map(props.objects.filter(object => object.kind === 'group').map(group => [group.id, group])));
  const groupMemberBounds = (object: SlideObject) => {
    const group = object.groupId === undefined ? undefined : groups().get(object.groupId);
    if (!group) return object.geometry;
    const current = bounds(group);
    return { ...object.geometry, x: object.geometry.x + current.x - group.geometry.x, y: object.geometry.y + current.y - group.geometry.y };
  };

  const start = (event: PointerEvent & { currentTarget: HTMLButtonElement }, object: SlideObject, direction: Direction) => {
    if (!event.isPrimary || event.button !== 0 || gesture() || !canAdjust(object, direction) || !canvas.clientWidth || !canvas.clientHeight) return;
    event.currentTarget.setPointerCapture(event.pointerId);
    props.onSelect(object.id);
    setGesture({
      object, direction, pointer: event.pointerId, startX: event.clientX, startY: event.clientY,
      emuPerPixelX: props.size.widthEmu / canvas.clientWidth,
      emuPerPixelY: props.size.heightEmu / canvas.clientHeight,
      original: props.geometry(object),
    });
  };

  const placementAt = (event: PointerEvent, active: Gesture) => {
    const x = event.clientX - active.startX;
    const y = event.clientY - active.startY;
    if (Math.abs(x) < 3 && Math.abs(y) < 3) return undefined;
    const startX = active.direction === 'move' ? active.original.x : active.original.cx;
    const startY = active.direction === 'move' ? active.original.y : active.original.cy;
    return adjust(active.original, active.direction,
      pointerDelta(startX, x, active.emuPerPixelX), pointerDelta(startY, y, active.emuPerPixelY));
  };

  const move = (event: PointerEvent) => {
    const active = gesture();
    if (active?.pointer === event.pointerId) setPreview(placementAt(event, active));
  };

  const clear = (event: PointerEvent) => {
    if (gesture()?.pointer !== event.pointerId) return;
    setGesture(undefined);
    setPreview(undefined);
  };

  const finish = (event: PointerEvent) => {
    const active = gesture();
    if (active?.pointer !== event.pointerId) return;
    const final = placementAt(event, active);
    clear(event);
    if (final && canAdjust(active.object, active.direction)) props.onChange(active.object, final);
  };

  const step = (event: KeyboardEvent, object: SlideObject, direction: Direction) => {
    if (gesture() || !canAdjust(object, direction) || event.altKey || event.ctrlKey || event.metaKey) return;
    const distance = emuPerMM * (event.shiftKey ? 10 : 1);
    const dx = event.key === 'ArrowLeft' ? -distance : event.key === 'ArrowRight' ? distance : 0;
    const dy = event.key === 'ArrowUp' ? -distance : event.key === 'ArrowDown' ? distance : 0;
    if (!dx && !dy) return;
    event.preventDefault();
    props.onSelect(object.id);
    props.onChange(object, adjust(props.geometry(object), direction, dx, dy));
  };

  return <div class="presentation-board">
    <div ref={canvas} class="presentation-canvas" role="group" aria-label={t('slideLayout')} aria-describedby="placement-help" style={{
      'background-color': props.background,
      'aspect-ratio': `${props.size.widthEmu} / ${props.size.heightEmu}`,
      'max-width': `min(42rem, ${Math.max(8, 27 * props.size.widthEmu / props.size.heightEmu)}rem)`,
    }}>
      <For each={props.objects}>{object => {
        const label = () => props.label(object);
        const selected = () => props.selectedID === object.id;
        return <div class="presentation-object" data-kind={object.kind} data-focused={selected()}
          data-preview={object.kind === 'group' ? 'group' : object.preview?.kind} data-rotated={Boolean(object.preview?.rotation)} style={{ ...placementStyle(bounds(object), props.size), 'z-index': object.layer }}>
          <button type="button" class="editor-action presentation-object-move" disabled={!props.editable}
            aria-label={t('slidePlacementObject', { object: label() })} aria-pressed={selected()} title={label()}
            onClick={() => props.onSelect(object.id)}
            onPointerDown={event => start(event, object, 'move')} onPointerMove={move} onPointerUp={finish}
            onPointerCancel={clear} onLostPointerCapture={clear} onKeyDown={event => step(event, object, 'move')}>
            <PreviewVisual object={object} size={props.size} text={props.text} picture={props.picture} label={object.kind === 'group' ? '' : label()}/>
          </button>
          <Show when={selected() && !sizeLocked(object)}>
            <button type="button" class="editor-action presentation-object-resize" disabled={!props.editable}
              aria-label={t('slidePlacementResize', { object: label() })} title={t('slidePlacementResize', { object: label() })}
              onPointerDown={event => start(event, object, 'resize')} onPointerMove={move} onPointerUp={finish}
              onPointerCancel={clear} onLostPointerCapture={clear} onKeyDown={event => step(event, object, 'resize')}/>
          </Show>
        </div>;
      }}</For>
      <GroupedVisuals objects={props.groupedObjects} geometry={groupMemberBounds} size={props.size} text={props.text} picture={props.picture}/>
    </div>
    <Show when={!props.objects.length}><p class="presentation-no-objects">{t('slideNoEditableObjects')}</p></Show>
    <p class="presentation-dimensions">{numberFormat().format(props.size.widthEmu / emuPerMM)} × {numberFormat().format(props.size.heightEmu / emuPerMM)} mm</p>
  </div>;
}
