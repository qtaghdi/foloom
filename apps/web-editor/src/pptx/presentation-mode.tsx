import { createEffect, createSignal, For, onMount, Show } from 'solid-js';
import { t } from '../i18n';
import { buttonClass as button } from '../ui/editor-chrome';
import { SlidePreview, type SlideSize } from './slide-preview';
import type { SlideObject } from './placement-types';

type PresentedSlide = { number: number; runs: string[]; objects: SlideObject[] };

export function PresentationMode(props: {
  slides: PresentedSlide[];
  size?: SlideSize;
  start: number;
  picture: (slide: number, id: number) => string;
  onClose: () => void;
  onSlide?: (number: number) => void;
}) {
  let dialog!: HTMLDialogElement;
  let fullscreenTarget!: HTMLDivElement;
  const [index, setIndex] = createSignal(Math.max(0, props.slides.findIndex(slide => slide.number === props.start)));
  const [fullscreenError, setFullscreenError] = createSignal(false);
  const slide = () => props.slides[index()];
  const jump = (value: number) => setIndex(Math.min(props.slides.length - 1, Math.max(0, value)));
  const go = (delta: number) => jump(index() + delta);
  const unsupportedText = (item: PresentedSlide) => {
    const rendered = new Set(item.objects.flatMap(object => object.preview && object.preview.kind !== 'picture' ? [object.preview.run] : []));
    return item.runs.filter((value, i) => value.trim() && (!props.size || !rendered.has(i + 1)));
  };
  const dismiss = () => {
    if (document.fullscreenElement === fullscreenTarget) void document.exitFullscreen().catch(() => undefined);
    props.onClose();
  };
  const toggleFullscreen = async () => {
    setFullscreenError(false);
    try {
      if (document.fullscreenElement === fullscreenTarget) await document.exitFullscreen();
      else await fullscreenTarget.requestFullscreen();
    } catch {
      setFullscreenError(true);
    }
  };
  const keydown = (event: KeyboardEvent) => {
    if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey || event.defaultPrevented) return;
    switch (event.key) {
      case 'ArrowRight':
      case 'PageDown':
        go(1);
        break;
      case 'ArrowLeft':
      case 'PageUp':
        go(-1);
        break;
      case 'Home':
        jump(0);
        break;
      case 'End':
        jump(props.slides.length - 1);
        break;
      case ' ':
        if (event.target instanceof HTMLButtonElement) return;
        go(1);
        break;
      default:
        return;
    }
    event.preventDefault();
  };
  createEffect(() => {
    const visible = slide();
    if (visible) props.onSlide?.(visible.number);
  });
  onMount(() => dialog.showModal());

  return <dialog ref={dialog} class="presentation-mode" aria-labelledby="presentation-mode-title" onClose={dismiss} onKeyDown={keydown}>
    <div ref={fullscreenTarget} class="presentation-mode-surface">
      <header class="presentation-mode-head">
        <div>
          <h2 id="presentation-mode-title">{t('presentationMode')}</h2>
          <p>{t('presentationModeHint')}</p>
          <Show when={fullscreenError()}><p role="alert">{t('presentationModeFullscreenUnavailable')}</p></Show>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <Show when={document.fullscreenEnabled}>
            <button type="button" class={button} onClick={() => void toggleFullscreen()}>{t('presentationModeFullscreen')}</button>
          </Show>
          <button type="button" class={button} onClick={() => dialog.close()} autofocus>{t('presentationModeExit')}</button>
        </div>
      </header>
      <div class="presentation-mode-body" aria-label={t('presentationModeSlide')} role="region">
        <Show when={slide()} keyed>{item =>
          <article class="presentation-mode-slide" aria-label={t('slideNumber', { number: index() + 1 })}>
            <Show when={props.size}>{size =>
              <SlidePreview size={size()} objects={item.objects}
                text={run => item.runs[run - 1] ?? ''}
                picture={id => props.picture(item.number, id)} audience/>
            }</Show>
            <Show when={unsupportedText(item).length}>
              <section class="presentation-mode-text" aria-label={t('presentationModeUnrendered')}>
                <h3>{t('presentationModeUnrendered')}</h3>
                <For each={unsupportedText(item)}>{text => <p>{text}</p>}</For>
              </section>
            </Show>
            <Show when={props.size && item.objects.some(object => object.preview?.kind !== undefined && object.preview.kind !== 'picture')}>
              <ul class="sr-only">
                <For each={item.objects}>{object => <Show when={object.preview && object.preview.kind !== 'picture' && item.runs[object.preview.run - 1]}>{text => <li>{text()}</li>}</Show>}</For>
              </ul>
            </Show>
          </article>
        }</Show>
      </div>
      <footer class="presentation-mode-controls">
        <button type="button" class={button} disabled={index() === 0} onClick={() => go(-1)}>{t('presentationModePrevious')}</button>
        <p aria-live="polite" aria-atomic="true">{t('presentationModeProgress', { current: index() + 1, total: props.slides.length })}</p>
        <button type="button" class={button} disabled={index() >= props.slides.length - 1} onClick={() => go(1)}>{t('presentationModeNext')}</button>
      </footer>
    </div>
  </dialog>;
}
