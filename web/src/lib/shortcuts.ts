// App-wide shortcuts. In the desktop app the native menu owns ⌘W and ⌘N
// (accelerators reach it before the webview) and relays them as the window
// events below; in a browser the keydown handler covers what the browser
// lets a page intercept (Chrome and Safari keep ⌘W for closing the tab).

/** Window events the desktop menu dispatches through ExecJS. */
export const CLOSE_STEP_EVENT = 'plumb:close-step';
export const NEW_QUERY_EVENT = 'plumb:new-query';

export interface ShortcutActions {
  closeStep: () => void;
  newQuery: () => void;
}

type KeyLike = Pick<KeyboardEvent, 'key' | 'metaKey' | 'ctrlKey' | 'altKey' | 'shiftKey'>;

/** The action a key press stands for, if any: ⌘W / Ctrl+W closes the current step. */
export function shortcutFor(e: KeyLike): keyof ShortcutActions | null {
  const mod = e.metaKey || e.ctrlKey;
  if (mod && !e.altKey && !e.shiftKey && e.key.toLowerCase() === 'w') return 'closeStep';
  return null;
}

/** Installs the shortcuts on target; returns a function that removes them. */
export function installShortcuts(target: Window, actions: ShortcutActions, desktop: boolean): () => void {
  const onKey = (e: KeyboardEvent) => {
    // A modal dialog owns the keyboard while it is open.
    if (e.defaultPrevented || document.querySelector('.modal-backdrop')) return;
    const action = shortcutFor(e);
    if (!action) return;
    e.preventDefault();
    actions[action]();
  };
  const onClose = () => actions.closeStep();
  const onNew = () => actions.newQuery();
  // In the desktop app the menu delivers ⌘W; handling the key too would close two steps.
  if (!desktop) target.addEventListener('keydown', onKey);
  target.addEventListener(CLOSE_STEP_EVENT, onClose);
  target.addEventListener(NEW_QUERY_EVENT, onNew);
  return () => {
    target.removeEventListener('keydown', onKey);
    target.removeEventListener(CLOSE_STEP_EVENT, onClose);
    target.removeEventListener(NEW_QUERY_EVENT, onNew);
  };
}
