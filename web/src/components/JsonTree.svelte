<script lang="ts">
  import { session } from '../lib/session.svelte';
  import type { Row } from '../lib/types';
  import JsonTree from './JsonTree.svelte';
  import { menuScope } from '../lib/tailMenu';

  interface Props {
    value: unknown;
    path?: string;
    source?: string;
    row?: Row;
    /** Time of the entry (epoch ms), for "Open timeline". */
    at?: number;
    depth?: number;
  }
  let { value, path = '', source, row, at, depth = 0 }: Props = $props();

  const AUTO_EXPAND_DEPTH = 2;
  let collapsed = $state<Record<string, boolean>>({});
  const scoped = menuScope();

  const entries = $derived(
    value && typeof value === 'object' ? Object.entries(value as Record<string, unknown>) : [],
  );

  function childPath(key: string): string {
    return path ? `${path}.${key}` : key;
  }

  function isObject(v: unknown): boolean {
    return v !== null && typeof v === 'object';
  }

  function display(v: unknown): string {
    if (typeof v === 'string') return JSON.stringify(v);
    return String(v);
  }

  function menu(e: MouseEvent, p: string, v: unknown) {
    session.menu = scoped({ x: e.clientX, y: e.clientY, path: p, value: v === null ? '' : String(v), source, row, at });
  }

  function isCollapsed(key: string, v: unknown): boolean {
    const size = Object.keys(v as object).length;
    return collapsed[key] ?? (depth >= AUTO_EXPAND_DEPTH || size > 30);
  }
</script>

<ul class="tree" class:root={depth === 0}>
  {#each entries as [key, v] (key)}
    <li>
      {#if isObject(v)}
        <button class="ghost toggle" onclick={() => (collapsed[key] = !isCollapsed(key, v))}>
          {isCollapsed(key, v) ? '▸' : '▾'} <span class="key">{key}</span>
          <span class="muted">{Array.isArray(v) ? `[${(v as unknown[]).length}]` : `{${Object.keys(v as object).length}}`}</span>
        </button>
        {#if !isCollapsed(key, v)}
          <JsonTree value={v} path={childPath(key)} {source} {row} {at} depth={depth + 1} />
        {/if}
      {:else}
        <span class="key">{key}</span>:
        <button class="leaf mono t-{v === null ? 'null' : typeof v}" onclick={(e) => menu(e, childPath(key), v)} title="Filter, exclude, group by…">{display(v)}</button>
      {/if}
    </li>
  {/each}
</ul>

<style>
  .tree { list-style: none; margin: 0; padding-left: 14px; font-family: var(--mono); font-size: 12px; }
  .tree.root { padding-left: 0; }
  li { padding: 1px 0; word-break: break-all; }
  .toggle { padding: 0 2px; font-family: inherit; font-size: inherit; }
  .key { color: var(--muted); }
  .leaf { all: unset; cursor: pointer; }
  .leaf:hover { text-decoration: underline; }
  .t-string { color: var(--ok); }
  .t-number { color: var(--accent); }
  .t-boolean, .t-null { color: var(--violet); }
</style>
