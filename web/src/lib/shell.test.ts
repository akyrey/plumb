import { describe, expect, it, vi } from 'vitest';
import { openExternalWith, saveFileWith, shareableLink } from './shell';

describe('shareableLink', () => {
  it('uses the page address in the browser', () => {
    expect(shareableLink({ href: 'http://localhost:7878/#t=abc', hash: '#t=abc' }, false)).toBe('http://localhost:7878/#t=abc');
  });

  it('builds a plumb:// link in the desktop app', () => {
    expect(shareableLink({ href: 'wails://localhost/#t=abc', hash: '#t=abc' }, true)).toBe('plumb://open#t=abc');
  });

  it('links to plumb itself when there is no Trail yet', () => {
    expect(shareableLink({ href: 'wails://localhost/', hash: '' }, true)).toBe('plumb://open');
  });
});

describe('openExternalWith', () => {
  it('opens a new tab in the browser', async () => {
    const open = vi.fn();
    const post = vi.fn();
    await openExternalWith('https://aws.example/x', { desktop: false, open, post });
    expect(open).toHaveBeenCalledWith('https://aws.example/x', '_blank', 'noopener');
    expect(post).not.toHaveBeenCalled();
  });

  it('asks plumb to open the system browser in the desktop app', async () => {
    const open = vi.fn();
    const post = vi.fn().mockResolvedValue({ opened: true });
    await openExternalWith('https://aws.example/x', { desktop: true, open, post });
    expect(post).toHaveBeenCalledWith('/api/open-external', { url: 'https://aws.example/x' });
    expect(open).not.toHaveBeenCalled();
  });
});

describe('saveFileWith', () => {
  it('downloads through the browser outside the desktop app', async () => {
    const download = vi.fn();
    const post = vi.fn();
    const saved = await saveFileWith('plumb.csv', 'a,b', 'text/csv', { desktop: false, download, post });
    expect(download).toHaveBeenCalledWith('plumb.csv', 'a,b', 'text/csv');
    expect(post).not.toHaveBeenCalled();
    expect(saved).toBe(true);
  });

  it('asks plumb to save the file in the desktop app', async () => {
    const download = vi.fn();
    const post = vi.fn().mockResolvedValue({ saved: true });
    const saved = await saveFileWith('plumb.json', '[]', 'application/json', { desktop: true, download, post });
    expect(post).toHaveBeenCalledWith('/api/save-file', { name: 'plumb.json', content: '[]' });
    expect(download).not.toHaveBeenCalled();
    expect(saved).toBe(true);
  });

  it('reports a cancelled Save dialog', async () => {
    const post = vi.fn().mockResolvedValue({ saved: false });
    const saved = await saveFileWith('plumb.json', '[]', 'application/json', { desktop: true, download: vi.fn(), post });
    expect(saved).toBe(false);
  });
});
