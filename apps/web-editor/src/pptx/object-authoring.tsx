import { createSignal, Show } from 'solid-js';
import { t } from '../i18n';
import { buttonClass as button } from '../ui/editor-chrome';
import type { Geometry, SlideObject, TextStyle } from './placement-types';

export type NativeShape = 'textBox' | 'rectangle' | 'ellipse';
export type AuthoringAction =
  | { add: { kind: NativeShape; text: string; geometry: Geometry } }
  | { add: { kind: 'picture'; base64: string; geometry: Geometry } }
  | { delete: number }
  | { move: { id: number; direction: 'forward' | 'backward' } }
  | { format: { id: number; style: TextStyle } };

export function AddSlideObject(props: {
  disabled: boolean;
  geometry: Geometry;
  identity: string;
  onChange: (action: AuthoringAction) => void;
}) {
  const [type, setType] = createSignal<NativeShape | 'picture'>('textBox');
  const [reading, setReading] = createSignal(false);
  const [error, setError] = createSignal('');
  const disabled = () => props.disabled || reading();
  const submit = async (input: FormData) => {
    if (disabled()) return;
    const kind = type();
    const geometry = props.geometry;
    if (kind !== 'picture') {
      props.onChange({ add: { kind, text: String(input.get('text') ?? ''), geometry } });
      return;
    }
    const file = input.get('picture');
    setError('');
    if (!(file instanceof File) || file.size < 1 || file.size > 512 * 1024) {
      setError(t('nativePictureLimit'));
      return;
    }
    const identity = props.identity;
    setReading(true);
    try {
      const bytes = new Uint8Array(await file.arrayBuffer());
      if (props.disabled || props.identity !== identity) {
        setError(t('nativePictureChanged'));
        return;
      }
      let binary = '';
      for (let start = 0; start < bytes.length; start += 8192) {
        binary += String.fromCharCode(...bytes.subarray(start, start + 8192));
      }
      props.onChange({ add: { kind, base64: btoa(binary), geometry } });
    } catch {
      setError(t('nativePictureReadError'));
    } finally {
      setReading(false);
    }
  };
  return <form class="mt-3 grid gap-2" onSubmit={event => {
    event.preventDefault();
    void submit(new FormData(event.currentTarget));
  }}>
    <div class="flex flex-wrap items-end gap-2">
      <label class="grid gap-1 text-sm">{t('nativeObject')}
        <select class="min-h-9 rounded-md border border-slate-300 bg-white px-2" value={type()} disabled={disabled()} onChange={event => {
          setError('');
          const value = event.currentTarget.value;
          if (value === 'textBox' || value === 'rectangle' || value === 'ellipse' || value === 'picture') setType(value);
        }}>
          <option value="textBox">{t('nativeTextBox')}</option>
          <option value="rectangle">{t('nativeRectangle')}</option>
          <option value="ellipse">{t('nativeEllipse')}</option>
          <option value="picture">{t('nativePicture')}</option>
        </select>
      </label>
      <Show when={type() === 'picture'} fallback={
        <label class="grid min-w-0 flex-1 gap-1 text-sm">{t('nativeObjectText')}
          <input class="min-h-9 min-w-0 rounded-md border border-slate-300 px-2" name="text" maxLength={4096} disabled={disabled()}/>
        </label>
      }>
        <label class="grid min-w-0 flex-1 gap-1 text-sm">{t('nativePictureFile')}
          <input class="min-h-9 min-w-0 rounded-md border border-slate-300 px-2" name="picture" type="file"
            accept="image/png,image/jpeg,.png,.jpg,.jpeg" disabled={disabled()} required
            onChange={() => setError('')}/>
        </label>
      </Show>
      <button type="submit" class={button} disabled={disabled()}>{t('nativeObjectAdd')}</button>
    </div>
    <Show when={error()}><p class="text-sm text-red-700" role="alert">{error()}</p></Show>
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
