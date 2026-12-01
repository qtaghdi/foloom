import { render } from 'solid-js/web';
import { createSignal } from 'solid-js';
import { expect, test, vi } from 'vitest';
import { PlacementBoard } from '../src/pptx/placement-board';
import type { Geometry, SlideObject } from '../src/pptx/placement-types';

const initial: Geometry = { x: 720_000, y: 1_080_000, cx: 1_440_000, cy: 720_000 };

function mountBoard(options: { locked?: boolean; readOnly?: boolean } = {}) {
  const host = document.body.appendChild(document.createElement('div'));
  const object: SlideObject = { id: 9, name: 'Fixture', kind: 'shape', geometry: initial, aspectLocked: Boolean(options.locked) };
  const changes = vi.fn();
  const dispose = render(() => {
    const [id, select] = createSignal<number>();
    const [bounds, setBounds] = createSignal(initial);
    return <PlacementBoard size={{ widthEmu: 3_600_000, heightEmu: 1_800_000 }} objects={[object]}
      editable={!options.readOnly} selectedID={id()} label={item => item.name} geometry={bounds}
      onSelect={select} onChange={(_, geometry) => { setBounds(geometry); changes(geometry); }}/>;
  }, host);
  const canvas = host.querySelector<HTMLDivElement>('.presentation-canvas')!;
  Object.defineProperties(canvas, { clientWidth: { value: 100 }, clientHeight: { value: 50 } });
  const shape = host.querySelector<HTMLDivElement>('.presentation-object')!;
  const move = host.querySelector<HTMLButtonElement>('.presentation-object-move')!;
  const resize = () => host.querySelector<HTMLButtonElement>('.presentation-object-resize');
  const capture = vi.fn();
  Object.defineProperty(move, 'setPointerCapture', { value: capture });
  return { shape, move, resize, changes, capture, release: () => { dispose(); host.remove(); } };
}

function pointer(target: HTMLElement, type: string, clientX: number, clientY: number, pointerId = 1) {
  target.dispatchEvent(new PointerEvent(type, { bubbles: true, pointerId, isPrimary: true, button: 0, clientX, clientY }));
}

function key(target: HTMLElement, value: string, shiftKey = false) {
  return target.dispatchEvent(new KeyboardEvent('keydown', { bubbles: true, cancelable: true, key: value, shiftKey }));
}

test('previews a drag, discards cancelled moves and stages one change on release', () => {
  const board = mountBoard();
  try {
    pointer(board.move, 'pointerdown', 10, 10);
    expect(board.capture).toHaveBeenCalledWith(1);
    pointer(board.move, 'pointermove', 20, 16, 2);
    expect(board.shape.style.left).toBe('20%');
    pointer(board.move, 'pointermove', 20, 16);
    expect(board.shape.style.left).toBe('30%');
    expect(board.changes).not.toHaveBeenCalled();

    pointer(board.move, 'pointercancel', 20, 16);
    expect(board.shape.style.left).toBe('20%');
    expect(board.changes).not.toHaveBeenCalled();

    pointer(board.move, 'pointerdown', 10, 10);
    pointer(board.move, 'pointerup', 11, 11);
    expect(board.changes).not.toHaveBeenCalled();

    pointer(board.move, 'pointerdown', 10, 10);
    pointer(board.move, 'pointerup', 20, 16);
    expect(board.changes).toHaveBeenCalledExactlyOnceWith({ ...initial, x: 1_080_000, y: 1_296_000 });
  } finally {
    board.release();
  }
});

test('uses arrow shortcuts for movement and resize, and hides resize for locked aspect ratios', () => {
  const board = mountBoard();
  const locked = mountBoard({ locked: true });
  const readOnly = mountBoard({ readOnly: true });
  try {
    expect(key(board.move, 'ArrowRight')).toBe(false);
    expect(board.changes).toHaveBeenLastCalledWith({ ...initial, x: 756_000 });
    expect(board.move.getAttribute('aria-pressed')).toBe('true');
    expect(key(board.resize()!, 'ArrowDown', true)).toBe(false);
    expect(board.changes).toHaveBeenLastCalledWith({ ...initial, x: 756_000, cy: 1_080_000 });

    locked.move.click();
    expect(locked.resize()).toBeNull();
    expect(key(locked.move, 'ArrowUp')).toBe(false);
    expect(locked.changes).toHaveBeenLastCalledWith({ ...initial, y: 1_044_000 });

    expect(readOnly.move.disabled).toBe(true);
    expect(key(readOnly.move, 'ArrowDown')).toBe(true);
    expect(readOnly.changes).not.toHaveBeenCalled();
  } finally {
    board.release();
    locked.release();
    readOnly.release();
  }
});
