import { describe, expect, it } from 'vitest';
import { draftOf, sameSource, sourceOf, sourceProblems, type SourceDraft } from './configSource';

const blank: SourceDraft = { kind: 'managed', path: '', url: '', branch: '', subdir: '' };

describe('sourceOf', () => {
  it('keeps only the fields of the kind', () => {
    const d = { ...blank, path: '/team', url: 'git@h:a/b.git' };
    expect(sourceOf({ ...d, kind: 'managed' })).toEqual({ kind: 'managed' });
    expect(sourceOf({ ...d, kind: 'folder' })).toEqual({ kind: 'folder', path: '/team' });
    expect(sourceOf({ ...d, kind: 'git' })).toEqual({ kind: 'git', url: 'git@h:a/b.git' });
  });

  it('trims git fields and the slashes around the folder', () => {
    expect(sourceOf({ ...blank, kind: 'git', url: ' https://h/a.git ', branch: ' main ', subdir: '/plumb/' })).toEqual({
      kind: 'git',
      url: 'https://h/a.git',
      branch: 'main',
      subdir: 'plumb',
    });
  });

  it('round-trips through draftOf', () => {
    const src = { kind: 'git' as const, url: 'git@h:a/b.git', branch: 'main', subdir: 'cfg' };
    expect(sourceOf(draftOf(src))).toEqual(src);
  });
});

describe('sameSource', () => {
  it('ignores fields the kind does not use', () => {
    expect(sameSource({ kind: 'managed' }, { kind: 'managed', path: '' })).toBe(true);
    expect(sameSource({ kind: 'git', url: 'a' }, { kind: 'git', url: 'a', branch: '' })).toBe(true);
    expect(sameSource({ kind: 'git', url: 'a' }, { kind: 'git', url: 'a', branch: 'main' })).toBe(false);
  });
});

describe('sourceProblems', () => {
  it('accepts complete drafts', () => {
    expect(sourceProblems(blank)).toEqual([]);
    expect(sourceProblems({ ...blank, kind: 'folder', path: '/team' })).toEqual([]);
    expect(sourceProblems({ ...blank, kind: 'git', url: 'git@github.com:acme/cfg.git', subdir: 'plumb' })).toEqual([]);
  });

  it.each([
    [{ kind: 'folder', path: ' ' }, 'Enter the folder'],
    [{ kind: 'folder', path: '~/team' }, 'full path'],
    [{ kind: 'git', url: '' }, 'Enter the URL'],
    [{ kind: 'git', url: 'https://ghp_token@github.com/a/b.git' }, 'token'],
    [{ kind: 'git', url: 'http://h/a.git' }, 'https://'],
    [{ kind: 'git', url: 'git@h:a/b.git', subdir: '../etc' }, 'inside the repository'],
  ] as const)('flags %o', (patch, want) => {
    expect(sourceProblems({ ...blank, ...patch }).join(' ')).toContain(want);
  });
});
