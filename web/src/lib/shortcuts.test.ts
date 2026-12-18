import { describe, expect, it } from 'vitest';
import { shortcutFor } from './shortcuts';

const key = (k: string, mods: Partial<KeyboardEvent> = {}) => ({
  key: k,
  metaKey: false,
  ctrlKey: false,
  altKey: false,
  shiftKey: false,
  ...mods,
});

describe('shortcutFor', () => {
  it('maps Cmd+W and Ctrl+W to closing the current step', () => {
    expect(shortcutFor(key('w', { metaKey: true }))).toBe('closeStep');
    expect(shortcutFor(key('W', { ctrlKey: true }))).toBe('closeStep');
  });

  it('ignores W without a modifier or with extra modifiers', () => {
    expect(shortcutFor(key('w'))).toBeNull();
    expect(shortcutFor(key('w', { metaKey: true, shiftKey: true }))).toBeNull();
    expect(shortcutFor(key('w', { metaKey: true, altKey: true }))).toBeNull();
  });

  it('ignores other keys', () => {
    expect(shortcutFor(key('q', { metaKey: true }))).toBeNull();
  });
});

describe('shortcutFor the command palette', () => {
  it('maps Cmd+K and Ctrl+K to opening the palette', () => {
    expect(shortcutFor(key('k', { metaKey: true }))).toBe('palette');
    expect(shortcutFor(key('K', { ctrlKey: true }))).toBe('palette');
  });

  it('leaves Cmd+W to the desktop menu but still handles Cmd+K there', () => {
    expect(shortcutFor(key('w', { metaKey: true }), true)).toBeNull();
    expect(shortcutFor(key('k', { metaKey: true }), true)).toBe('palette');
  });

  it('ignores K without a modifier or with extra modifiers', () => {
    expect(shortcutFor(key('k'))).toBeNull();
    expect(shortcutFor(key('k', { metaKey: true, shiftKey: true }))).toBeNull();
  });
});
