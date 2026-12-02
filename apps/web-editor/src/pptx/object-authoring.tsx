import { Show } from 'solid-js';
import { t } from '../i18n';
import { buttonClass as button } from '../ui/editor-chrome';
import type { Geometry, SlideObject, TextStyle } from './placement-types';

export type NativeShape = 'textBox' | 'rectangle' | 'ellipse';
export type AuthoringAction =
  | { add: { kind: NativeShape; text: string; geometry: Geometry } }
  | { delete: number }
  | { move: { id: number; direction: 'forward' | 'backward' } }
  | { format: { id: number; style: TextStyle } };

export function AddSlideObject(props: {
  disabled: boolean;
  geometry: Geometry;
  onChange: (action: AuthoringAction) => void;
}) {
  return <form class="mt-3 grid gap-2" onSubmit={event => {
    event.preventDefault();
    const input = new FormData(event.currentTarget);
    const kind = input.get('kind');
    if (props.disabled || (kind !== 'textBox' && kind !== 'rectangle' && kind !== 'ellipse')) return;
    props.onChange({ add: { kind, text: String(input.get('text') ?? ''), geometry: props.geometry } });
  }}>
    <div class="flex flex-wrap items-end gap-2">
      <label class="grid gap-1 text-sm">{t('nativeObject')}
        <select class="min-h-9 rounded-md border border-slate-300 bg-white px-2" name="kind" disabled={props.disabled}>
          <option value="textBox">{t('nativeTextBox')}</option>
          <option value="rectangle">{t('nativeRectangle')}</option>
          <option value="ellipse">{t('nativeEllipse')}</option>
        </select>
      </label>
      <label class="grid min-w-0 flex-1 gap-1 text-sm">{t('nativeObjectText')}
        <input class="min-h-9 min-w-0 rounded-md border border-slate-300 px-2" name="text" maxLength={4096} disabled={props.disabled}/>
      </label>
      <button type="submit" class={button} disabled={props.disabled}>{t('nativeObjectAdd')}</button>
    </div>
  </form>;
}

export function EditSlideObject(props: {
  object: SlideObject;
  disabled: boolean;
  onChange: (action: AuthoringAction) => void;
}) {
  const status = () => props.object.authoring;
  return <Show when={status()}>{authority =>
    <div class="mt-3 grid gap-2" role="group" aria-label={t('nativeObjectTools')}>
      <div class="flex flex-wrap gap-2">
        <button type="button" class={button} disabled={props.disabled || !authority().back} onClick={() => props.onChange({ move: { id: props.object.id, direction: 'backward' } })}>{t('nativeObjectBack')}</button>
        <button type="button" class={button} disabled={props.disabled || !authority().forward} onClick={() => props.onChange({ move: { id: props.object.id, direction: 'forward' } })}>{t('nativeObjectForward')}</button>
        <button type="button" class={button} disabled={props.disabled || !authority().delete} onClick={() => {
          if (window.confirm(t('nativeObjectDeleteConfirm'))) props.onChange({ delete: props.object.id });
        }}>{t('nativeObjectDelete')}</button>
      </div>
      <Show when={authority().style} keyed>{style =>
        <form class="flex flex-wrap items-end gap-2" onSubmit={event => {
          event.preventDefault();
          const input = new FormData(event.currentTarget);
          const size = Number(input.get('size'));
          if (props.disabled || !Number.isInteger(size) || size < 6 || size > 72) return;
          props.onChange({ format: { id: props.object.id, style: { size, bold: input.has('bold'), italic: input.has('italic') } } });
        }}>
          <label class="grid gap-1 text-sm">{t('nativeFontSize')}
            <input class="min-h-9 w-20 rounded-md border border-slate-300 px-2" name="size" type="number" min="6" max="72" step="1" required value={style.size} disabled={props.disabled}/>
          </label>
          <label class="flex min-h-9 items-center gap-1 text-sm"><input name="bold" type="checkbox" checked={style.bold} disabled={props.disabled}/>{t('nativeFontBold')}</label>
          <label class="flex min-h-9 items-center gap-1 text-sm"><input name="italic" type="checkbox" checked={style.italic} disabled={props.disabled}/>{t('nativeFontItalic')}</label>
          <button type="submit" class={button} disabled={props.disabled}>{t('nativeFontSave')}</button>
        </form>
      }</Show>
    </div>
  }</Show>;
}
