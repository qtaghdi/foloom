import { expect, it, vi } from 'vitest';
import { bindToolbarAccessibility } from '../src/univer-toolbar';

it('labels overflow tools and returns keyboard focus to the font input', async () => {
  const container = document.createElement('div');
  container.innerHTML = `<div data-u-comp="ribbon-toolbar">
    <button data-slot="popover-trigger" aria-expanded="false" aria-controls="test-overflow"></button>
  </div>`;
  document.body.append(container);
  const dispose = bindToolbarAccessibility(container, () => false);
  const more = container.querySelector('button')!;
  const panel = document.createElement('div');
  panel.id = 'test-overflow';
  panel.innerHTML = `<div data-u-command="sheet.command.set-range-font-family" data-slot="dropdown-menu-trigger"><input></div><button>서식</button>`;
  try {
    for (const control of panel.querySelectorAll('input, button')) {
      vi.spyOn(control, 'getClientRects').mockReturnValue([{ width: 24 }] as unknown as DOMRectList);
    }
    expect(more.getAttribute('aria-label')).toBe('서식 도구 더보기');
    more.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
    more.setAttribute('aria-expanded', 'true');
    document.body.append(panel);
    await Promise.resolve();
    const input = panel.querySelector('input')!;
    const trigger = input.parentElement!;
    expect(document.activeElement).toBe(input);
    expect(input.getAttribute('aria-label')).toBe('글꼴');
    const keys: string[] = [];
    trigger.addEventListener('keydown', event => keys.push(event.key));
    input.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', altKey: true, bubbles: true, cancelable: true }));
    expect(keys).toEqual(['ArrowDown']);
    trigger.focus();
    expect(document.activeElement).toBe(input);
    input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab', bubbles: true, cancelable: true }));
    expect(document.activeElement).toBe(panel.querySelector('button'));
  } finally {
    dispose();
    panel.remove();
    container.remove();
  }
});

it('styles history commands as labeled icons without replacing command handlers or disabled state', () => {
  const container = document.createElement('div');
  container.innerHTML = '<button data-u-command="univer.command.undo" disabled><svg/></button><button data-u-command="univer.command.redo"><svg/></button>';
  document.body.append(container);
  const redo = container.querySelectorAll('button')[1]!;
  const action = vi.fn(); redo.addEventListener('click', action);
  const dispose = bindToolbarAccessibility(container, () => false);
  const undo = container.querySelector('button')!;
  expect(undo.dataset.workspaceHistory).toBe('undo'); expect(undo.disabled).toBe(true);
  expect(undo.getAttribute('aria-label')).toBe('실행 취소'); expect(undo.title).toContain('Ctrl/⌘ Z');
  expect(redo.dataset.workspaceHistory).toBe('redo'); expect(redo.getAttribute('aria-keyshortcuts')).toContain('Meta+Shift+Z');
  redo.click(); expect(action).toHaveBeenCalledOnce();
  dispose(); container.remove();
});

it('labels the existing worksheet add control and transfers the keyboard action to it', async () => {
  const container = document.createElement('div');
  container.innerHTML = `<button data-u-comp="sheet-bar-append-button"><svg class="univerjs-icon-increase-icon"/></button>
    <div data-u-comp="slide-tab-item" data-id="sheet-1" role="tab" tabindex="0" aria-selected="true">Sheet1</div>`;
  document.body.append(container);
  const button = container.querySelector('button')!;
  const activate = vi.fn();
  button.addEventListener('click', activate);
  const dispose = bindToolbarAccessibility(container, () => false);
  try {
    expect(button.getAttribute('aria-label')).toBe('워크시트 추가');
    expect(button.getAttribute('data-embed-interaction-boundary-owner')).toBe('foloom-add-sheet');
    button.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true }));
    expect(activate).toHaveBeenCalledOnce();
    button.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', repeat: true, bubbles: true, cancelable: true }));
    expect(activate).toHaveBeenCalledOnce();
    const tab = container.querySelector<HTMLElement>('[role="tab"]')!;
    const focus = vi.spyOn(document, 'hasFocus').mockReturnValue(true);
    try {
      tab.dataset.id = 'sheet-2';
      tab.replaceWith(tab.cloneNode(true));
      await Promise.resolve();
      expect(document.activeElement).toBe(container.querySelector('[role="tab"]'));
    } finally {
      focus.mockRestore();
    }
    button.disabled = true;
    button.dispatchEvent(new KeyboardEvent('keydown', { key: ' ', bubbles: true, cancelable: true }));
    expect(activate).toHaveBeenCalledOnce();
  } finally {
    dispose();
    container.remove();
  }
});

it('leaves idle grid focus only during browser Tab navigation', () => {
  const container = document.createElement('div');
  container.innerHTML = `
    <div data-u-comp="formula-bar"><input aria-label="범위"/></div>
    <div id="__editor___INTERNAL_EDITOR__DOCS_NORMAL" data-u-comp="editor" tabindex="-1" contenteditable="true"></div>
    <footer>
      <button data-u-comp="sheet-bar-append-button"><svg class="univerjs-icon-increase-icon"/></button>
      <button data-u-comp="sheet-bar-append-button" aria-label="시트 목록"></button>
    </footer>
  `;
  document.body.append(container);
  let editing = false;
  const dispose = bindToolbarAccessibility(container, () => editing);
  const name = container.querySelector('input')!;
  const editor = container.querySelector<HTMLElement>('[data-u-comp="editor"]')!;
  const [add, list] = container.querySelectorAll('button');
  const tab = (target: HTMLElement, shiftKey = false) => {
    const event = new KeyboardEvent('keydown', { key: 'Tab', bubbles: true, cancelable: true, shiftKey });
    target.dispatchEvent(event);
    return event.defaultPrevented;
  };

  try {
    expect(list?.getAttribute('data-embed-interaction-boundary-owner')).toBe('foloom-sheet-controls');
    name.focus();
    expect(tab(name)).toBe(false);
    editor.focus();
    expect(tab(editor)).toBe(true);
    expect(document.activeElement).toBe(add);
    editor.focus();
    expect(tab(editor, true)).toBe(true);
    expect(document.activeElement).toBe(name);

    editor.focus();
    editing = true;
    expect(tab(editor)).toBe(false);
    expect(document.activeElement).toBe(editor);

    editing = false;
    editor.dispatchEvent(new Event('pointerdown', { bubbles: true }));
    expect(tab(editor)).toBe(false);
    expect(document.activeElement).toBe(editor);
  } finally {
    dispose();
    container.remove();
  }
});
