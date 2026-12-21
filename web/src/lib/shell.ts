import { post } from './api';
import { download } from './results';

/** isDesktop reports whether plumb runs in its desktop app (the server marks index.html). */
export function isDesktop(): boolean {
  return document.querySelector<HTMLMetaElement>('meta[name="plumb-shell"]')?.content === 'desktop';
}

/**
 * shareableLink is the link "Copy link" puts on the clipboard. The desktop
 * app's own address (wails://…) means nothing elsewhere, so it shares a
 * plumb://open link carrying the same Trail fragment instead.
 */
export function shareableLink(loc: Pick<Location, 'href' | 'hash'>, desktop: boolean = isDesktop()): string {
  return desktop ? `plumb://open${loc.hash}` : loc.href;
}

interface OpenDeps {
  desktop: boolean;
  open: (url: string, target: string, features: string) => unknown;
  post: (path: string, body: unknown) => Promise<unknown>;
}

/** openExternalWith opens url in a browser tab, or through plumb in the desktop app. */
export async function openExternalWith(url: string, deps: OpenDeps): Promise<void> {
  if (deps.desktop) {
    // The desktop webview ignores window.open and target=_blank.
    await deps.post('/api/open-external', { url });
    return;
  }
  deps.open(url, '_blank', 'noopener');
}

export function openExternal(url: string): Promise<void> {
  return openExternalWith(url, { desktop: isDesktop(), open: window.open.bind(window), post });
}

interface SaveDeps {
  desktop: boolean;
  download: (name: string, content: string, type: string) => void;
  post: (path: string, body: unknown) => Promise<unknown>;
}

/**
 * saveFileWith saves an export: a browser download, or the native Save
 * dialog in the desktop app, whose webview drops <a download> clicks.
 * It reports false when the user cancels the dialog.
 */
export async function saveFileWith(name: string, content: string, type: string, deps: SaveDeps): Promise<boolean> {
  if (!deps.desktop) {
    deps.download(name, content, type);
    return true;
  }
  const res = (await deps.post('/api/save-file', { name, content })) as { saved: boolean };
  return res.saved;
}

export function saveFile(name: string, content: string, type: string): Promise<boolean> {
  return saveFileWith(name, content, type, { desktop: isDesktop(), download, post });
}
