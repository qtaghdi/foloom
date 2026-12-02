import { createEffect, createSignal, For, onCleanup, onMount, Show } from 'solid-js';
import { Portal } from 'solid-js/web';
import { t } from '../i18n';
import { buttonClass as button } from '../ui/editor-chrome';
import { previewTextRunNumbers, SlidePreview, type SlideSize } from './slide-preview';
import type { SlideObject } from './placement-types';

type PresentedSlide = { number: number; runs: string[]; objects: SlideObject[]; groupedObjects?: SlideObject[]; background?: string; notes?: { runs: string[] } };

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
  const [audience, setAudience] = createSignal<{ window: Window; body: HTMLElement }>();
  const [audienceError, setAudienceError] = createSignal(false);
  const slide = () => props.slides[index()];
  const jump = (value: number) => setIndex(Math.min(props.slides.length - 1, Math.max(0, value)));
  const go = (delta: number) => jump(index() + delta);
  const allObjects = (item: PresentedSlide) => [...item.objects, ...item.groupedObjects ?? []];
  const unsupportedText = (item: PresentedSlide) => {
    const rendered = new Set(allObjects(item).flatMap(previewTextRunNumbers));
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
  const closeAudience = () => {
    const active = audience();
    if (!active) return;
    setAudience(undefined);
    active.window.removeEventListener('keydown', keydown);
    active.window.removeEventListener('pagehide', closeAudience);
    active.window.close();
  };
  const openAudience = () => {
    setAudienceError(false);
    if (audience() && !audience()?.window.closed) {
      audience()?.window.focus();
      return;
    }
    const popup = window.open('', '_blank', 'popup');
    if (!popup) {
      setAudienceError(true);
      return;
    }
    try {
      popup.opener = null;
      const display = popup.document;
      display.title = t('presentationAudience');
      display.documentElement.lang = document.documentElement.lang;
      display.body.className = 'presentation-audience';
      for (const sheet of document.querySelectorAll<HTMLLinkElement | HTMLStyleElement>('link[rel="stylesheet"], style')) {
        const copy = display.importNode(sheet, true);
        if (copy.tagName === 'LINK') (copy as HTMLLinkElement).href = (sheet as HTMLLinkElement).href;
        display.head.append(copy);
      }
      popup.addEventListener('keydown', keydown);
      popup.addEventListener('pagehide', closeAudience, { once: true });
      setAudience({ window: popup, body: display.body });
    } catch {
      popup.close();
      setAudienceError(true);
    }
  };
  onCleanup(closeAudience);
  createEffect(() => {
    const visible = slide();
    if (visible) props.onSlide?.(visible.number);
  });
  onMount(() => dialog.showModal());

  const stage = () => <Show when={slide()} keyed>{item =>
    <article class="presentation-mode-slide" aria-label={t('slideNumber', { number: index() + 1 })}>
      <Show when={props.size}>{size =>
        <SlidePreview size={size()} objects={item.objects} groupedObjects={item.groupedObjects} background={item.background}
          text={run => item.runs[run - 1] ?? ''}
          picture={id => props.picture(item.number, id)} audience/>
      }</Show>
      <Show when={unsupportedText(item).length}>
        <section class="presentation-mode-text" aria-label={t('presentationModeUnrendered')}>
          <h3>{t('presentationModeUnrendered')}</h3>
          <For each={unsupportedText(item)}>{text => <p>{text}</p>}</For>
        </section>
      </Show>
      <Show when={props.size && allObjects(item).some(object => previewTextRunNumbers(object).length > 0)}>
        <ul class="sr-only">
          <For each={allObjects(item)}>{object => <Show when={previewTextRunNumbers(object).map(run => item.runs[run - 1] ?? '').join('')}>{text => <li>{text()}</li>}</Show>}</For>
        </ul>
      </Show>
    </article>
  }</Show>;

  return <dialog ref={dialog} class="presentation-mode" aria-labelledby="presentation-mode-title" onClose={dismiss} onKeyDown={keydown}>
    <div ref={fullscreenTarget} class="presentation-mode-surface">
      <header class="presentation-mode-head">
        <div>
          <h2 id="presentation-mode-title">{t('presentationMode')}</h2>
          <p>{t('presentationModeHint')}</p>
          <Show when={audienceError()}><p role="alert">{t('presentationAudienceUnavailable')}</p></Show>
          <Show when={fullscreenError()}><p role="alert">{t('presentationModeFullscreenUnavailable')}</p></Show>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <Show when={audience()} fallback={<button type="button" class={button} onClick={openAudience}>{t('presentationAudienceOpen')}</button>}>
            <button type="button" class={button} onClick={closeAudience}>{t('presentationAudienceClose')}</button>
          </Show>
          <Show when={document.fullscreenEnabled}>
            <button type="button" class={button} onClick={() => void toggleFullscreen()}>{t('presentationModeFullscreen')}</button>
          </Show>
          <button type="button" class={button} onClick={() => dialog.close()} autofocus>{t('presentationModeExit')}</button>
        </div>
      </header>
      <div class="presentation-mode-body" aria-label={t('presentationModeSlide')} role="region">
        <div class="presentation-mode-content" data-presenter={Boolean(audience())}>
          <div>{stage()}</div>
          <Show when={audience()}>
            <aside class="presentation-mode-text" aria-label={t('slideSpeakerNotes')}>
              <h3>{t('slideSpeakerNotes')}</h3>
              <For each={slide()?.notes?.runs.filter(text => text.trim())} fallback={<p>{t('slideSpeakerNotesUnavailable')}</p>}>{text => <p>{text}</p>}</For>
            </aside>
          </Show>
        </div>
      </div>
      <footer class="presentation-mode-controls">
        <button type="button" class={button} disabled={index() === 0} onClick={() => go(-1)}>{t('presentationModePrevious')}</button>
        <p aria-live="polite" aria-atomic="true">{t('presentationModeProgress', { current: index() + 1, total: props.slides.length })}</p>
        <button type="button" class={button} disabled={index() >= props.slides.length - 1} onClick={() => go(1)}>{t('presentationModeNext')}</button>
      </footer>
    </div>
    <Show when={audience()} keyed>{display =>
      <Portal mount={display.body}>
        <main class="presentation-audience-stage" aria-label={t('presentationModeSlide')}>{stage()}</main>
      </Portal>
    }</Show>
  </dialog>;
}
