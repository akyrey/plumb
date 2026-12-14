import { post } from './api';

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
