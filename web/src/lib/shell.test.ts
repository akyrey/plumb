import { describe, expect, it, vi } from 'vitest';
import { openExternalWith, shareableLink } from './shell';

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
