// App-wide shortcuts. In the desktop app the native menu owns ⌘W and ⌘N
// (accelerators reach it before the webview) and relays them as the window
// events below; in a browser the keydown handler covers what the browser
// lets a page intercept (Chrome and Safari keep ⌘W for closing the tab).

/** Window events the desktop menu dispatches through ExecJS. */
export const CLOSE_STEP_EVENT = 'plumb:close-step';
export const NEW_QUERY_EVENT = 'plumb:new-query';
export const TEAM_CONFIG_SOURCE_EVENT = 'plumb:team-config-source';

export interface ShortcutActions {
  closeStep: () => void;
  newQuery: () => void;
  palette: () => void;
  /** Opens the team config dialog on its Source tab (desktop menu only). */
  configSource: () => void;
}

type KeyLike = Pick<KeyboardEvent, 'key' | 'metaKey' | 'ctrlKey' | 'altKey' | 'shiftKey'>;

/**
 * The action a key press stands for, if any: ⌘K / Ctrl+K opens the command
 * palette, ⌘W / Ctrl+W closes the current step (except in the desktop app,
 * whose menu delivers ⌘W itself).
 */
export function shortcutFor(e: KeyLike, desktop = false): keyof ShortcutActions | null {
  if (!(e.metaKey || e.ctrlKey) || e.altKey || e.shiftKey) return null;
  const k = e.key.toLowerCase();
  if (k === 'k') return 'palette';
  if (k === 'w' && !desktop) return 'closeStep';
  return null;
}

/** Installs the shortcuts on target; returns a function that removes them. */
export function installShortcuts(target: Window, actions: ShortcutActions, desktop: boolean): () => void {
  const onKey = (e: KeyboardEvent) => {
    // A modal dialog owns the keyboard while it is open.
    if (e.defaultPrevented || document.querySelector('.modal-backdrop')) return;
    const action = shortcutFor(e, desktop);
    if (!action) return;
    e.preventDefault();
    actions[action]();
  };
  const onClose = () => actions.closeStep();
  const onNew = () => actions.newQuery();
  const onSource = () => actions.configSource();
  target.addEventListener('keydown', onKey);
  target.addEventListener(CLOSE_STEP_EVENT, onClose);
  target.addEventListener(NEW_QUERY_EVENT, onNew);
  target.addEventListener(TEAM_CONFIG_SOURCE_EVENT, onSource);
  return () => {
    target.removeEventListener('keydown', onKey);
    target.removeEventListener(CLOSE_STEP_EVENT, onClose);
    target.removeEventListener(NEW_QUERY_EVENT, onNew);
    target.removeEventListener(TEAM_CONFIG_SOURCE_EVENT, onSource);
  };
}
