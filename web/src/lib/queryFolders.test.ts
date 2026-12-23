import { describe, expect, it } from 'vitest';
import { folderPath, parseClosed, queryTree, toggled } from './queryFolders';
import type { SavedQuery } from './types';

const q = (name: string): SavedQuery => ({ id: name.toLowerCase(), name, query: '' });

describe('folderPath', () => {
  it.each([
    ['title', [], 'title'],
    ['SSO/title-1', ['SSO'], 'title-1'],
    ['SSO / Login / Failed', ['SSO', 'Login'], 'Failed'],
    // A slash that starts a URL path is part of the title, and so is all after it.
    ['Errors on /v1/users', [], 'Errors on /v1/users'],
    ['SSO/Errors on /v1/users', ['SSO'], 'Errors on /v1/users'],
    ['/v1/users', [], '/v1/users'],
    // No folder or title is ever empty.
    ['SSO/', [], 'SSO/'],
    ['SSO//title', ['SSO'], '/title'],
  ])('splits %s', (name, folders, label) => {
    expect(folderPath(name)).toEqual({ folders, label });
  });
});

describe('queryTree', () => {
  it('groups queries into nested folders with counts, sorted by name', () => {
    const tree = queryTree([q('Zed'), q('SSO/b'), q('SSO/Login/x'), q('App/c'), q('SSO/a')]);
    expect(tree.queries.map((l) => l.label)).toEqual(['Zed']);
    expect(tree.folders.map((f) => [f.name, f.count])).toEqual([['App', 1], ['SSO', 3]]);
    const sso = tree.folders[1];
    expect(sso.queries.map((l) => l.label)).toEqual(['a', 'b']);
    expect(sso.folders.map((f) => [f.path, f.count])).toEqual([['SSO/Login', 1]]);
  });

  it('keeps a query named like a folder next to it', () => {
    const tree = queryTree([q('SSO'), q('SSO/a')]);
    expect(tree.queries.map((l) => l.label)).toEqual(['SSO']);
    expect(tree.folders.map((f) => f.name)).toEqual(['SSO']);
  });

  it('is empty without queries', () => {
    expect(queryTree([])).toEqual({ folders: [], queries: [] });
  });
});

describe('closed folders', () => {
  it('toggles a folder without changing the original', () => {
    const closed = ['App'];
    expect(toggled(closed, 'SSO')).toEqual(['App', 'SSO']);
    expect(toggled(closed, 'App')).toEqual([]);
    expect(closed).toEqual(['App']);
  });

  it('reads stored folders and ignores anything else', () => {
    expect(parseClosed('["SSO",3]')).toEqual(['SSO']);
    expect(parseClosed('{"a":1}')).toEqual([]);
    expect(parseClosed('nope')).toEqual([]);
    expect(parseClosed(null)).toEqual([]);
  });
});
