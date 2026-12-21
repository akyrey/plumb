// Where the team config comes from (docs/adr/0007): plumb's own folder
// (started from the example config), a folder of the user's, or a git
// repository plumb keeps pulled, which is read-only. Shapes the server
// exchanges and the pure helpers behind the Source tab.

export type SourceKind = 'managed' | 'folder' | 'git';

export interface ConfigSource {
  kind: SourceKind;
  path?: string;
  url?: string;
  branch?: string;
  subdir?: string;
}

/** Mirrors httpapi.sourceView. */
export interface ConfigSourceView {
  source: ConfigSource;
  description: string;
  dir: string;
  readOnly: boolean;
  /** False when --config or $PLUMB_CONFIG chose the folder. */
  canChange: boolean;
  pinned: boolean;
  revision?: string;
  /** Why the last pull failed; the previous commit is in use. */
  syncError?: string;
  /** Why the chosen source could not be used at start (plumb's own is in use). */
  startError?: string;
}

/** What the Source form edits: every field of every kind, kept while switching kinds. */
export interface SourceDraft {
  kind: SourceKind;
  path: string;
  url: string;
  branch: string;
  subdir: string;
}

export const KIND_LABELS: Record<SourceKind, string> = {
  managed: "plumb's own",
  folder: 'Local folder',
  git: 'Git repository (read-only)',
};

export function draftOf(src: ConfigSource): SourceDraft {
  return { kind: src.kind, path: src.path ?? '', url: src.url ?? '', branch: src.branch ?? '', subdir: src.subdir ?? '' };
}

/** The source a draft stands for, with only the fields its kind uses. */
export function sourceOf(d: SourceDraft): ConfigSource {
  switch (d.kind) {
    case 'folder':
      return { kind: 'folder', path: d.path.trim() };
    case 'git': {
      const src: ConfigSource = { kind: 'git', url: d.url.trim() };
      if (d.branch.trim()) src.branch = d.branch.trim();
      const subdir = d.subdir.trim().replace(/^\/+|\/+$/g, '');
      if (subdir) src.subdir = subdir;
      return src;
    }
    default:
      return { kind: 'managed' };
  }
}

/** Whether a draft names the source already in use. */
export function sameSource(a: ConfigSource, b: ConfigSource): boolean {
  return JSON.stringify(sourceOf(draftOf(a))) === JSON.stringify(sourceOf(draftOf(b)));
}

/**
 * Problems to fix before the draft is sent. The server checks again (and
 * more: it refuses option-like URLs and unsupported transports).
 */
export function sourceProblems(d: SourceDraft): string[] {
  const out: string[] = [];
  if (d.kind === 'folder') {
    const p = d.path.trim();
    if (!p) out.push('Enter the folder that contains plumb.yaml.');
    else if (p.startsWith('~')) out.push('Write the folder as a full path: ~ is not expanded.');
  }
  if (d.kind === 'git') {
    const url = d.url.trim();
    if (!url) out.push('Enter the URL of the git repository.');
    else if (/^https:\/\/[^/@]*@/.test(url)) out.push("Don't put a user or token in the URL: plumb uses git's credential helper.");
    else if (/^http:\/\//.test(url)) out.push('Use https:// (plain http is not supported).');
    if (d.subdir.trim().split('/').includes('..')) out.push('The folder must be inside the repository.');
  }
  return out;
}
