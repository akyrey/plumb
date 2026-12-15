<script lang="ts">
  import { onMount } from 'svelte';
  import { ApiError, get, put } from '../lib/api';
  import { session } from '../lib/session.svelte';
  import type { TeamConfigFile as FileView, TeamSettings, TeamSettingsView } from '../lib/teamConfig';
  import TeamConfigForm from './TeamConfigForm.svelte';
  import TeamConfigFile from './TeamConfigFile.svelte';

  type Tab = 'settings' | 'file';

  let tab = $state<Tab>('settings');
  let settings = $state<TeamSettingsView | null>(null);
  let file = $state<FileView | null>(null);
  let loadError = $state('');
  let saveError = $state('');
  let stale = $state(false);
  let busy = $state(false);
  // Bumped after a save or reload so the editors start again from the file.
  let generation = $state(0);

  function message(err: unknown): string {
    return err instanceof Error ? err.message : String(err);
  }

  async function load(t: Tab) {
    tab = t;
    loadError = '';
    saveError = '';
    stale = false;
    try {
      if (t === 'settings') settings = await get<TeamSettingsView>('/api/config/settings');
      else file = await get<FileView>('/api/config/file');
      generation++;
    } catch (err) {
      loadError = message(err);
    }
  }

  onMount(() => load('settings'));

  function close() {
    if (!busy) session.teamConfigOpen = false;
  }

  async function save<T>(request: () => Promise<T>, done: (v: T) => void) {
    busy = true;
    saveError = '';
    stale = false;
    try {
      done(await request());
      generation++;
      session.notify('Saved plumb.yaml. Commit it in your team config repo to share it.');
      // Pattern, Apps or Environments may have changed: rediscover the log groups.
      await session.loadBootstrap(true);
    } catch (err) {
      stale = err instanceof ApiError && err.code === 'conflict';
      saveError = message(err);
    } finally {
      busy = false;
    }
  }

  function saveSettings(s: TeamSettings) {
    if (!settings) return;
    const version = settings.version;
    save(
      () => put<TeamSettingsView>('/api/config/settings', { version, settings: s }),
      (v) => (settings = v),
    );
  }

  function saveFile(text: string) {
    if (!file) return;
    const version = file.version;
    save(
      () => put<FileView>('/api/config/file', { version, text }),
      (v) => (file = v),
    );
  }

  function onKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape') close();
  }
</script>

<svelte:window onkeydown={onKeydown} />

<div class="modal-backdrop">
  <div class="modal wide" role="dialog" aria-modal="true" aria-labelledby="team-config-title" data-testid="team-config">
    <div class="head">
      <h3 id="team-config-title">Team config</h3>
      <nav class="tabs" aria-label="Team config views">
        <button class:active={tab === 'settings'} onclick={() => load('settings')} disabled={busy} data-testid="cfg-tab-settings">Settings</button>
        <button class:active={tab === 'file'} onclick={() => load('file')} disabled={busy} data-testid="cfg-tab-file">plumb.yaml</button>
      </nav>
    </div>
    {#if (tab === 'settings' ? settings : file)?.path}
      <p class="muted path mono" title="plumb writes here; it never runs git">{(tab === 'settings' ? settings : file)?.path}</p>
    {/if}

    {#if loadError}
      <div class="err-box">
        {loadError}
        {#if tab === 'settings'}<p>Fix the file in the <button class="link" onclick={() => load('file')}>plumb.yaml</button> tab.</p>{/if}
      </div>
      <div class="buttons"><button onclick={close}>Close</button></div>
    {:else}
      {#if saveError}
        <div class="err-box" data-testid="cfg-save-error">
          <pre>{saveError}</pre>
          {#if stale}<button onclick={() => load(tab)}>Reload the file</button>{/if}
        </div>
      {/if}
      {#if tab === 'settings'}
        {#if settings}
          {#key generation}
            <TeamConfigForm initial={settings.settings} {busy} onsave={saveSettings} oncancel={close} />
          {/key}
        {:else}
          <span class="muted">Loading…</span>
        {/if}
      {:else if file}
        {#key generation}
          <TeamConfigFile {file} {busy} onsave={saveFile} oncancel={close} />
        {/key}
      {:else}
        <span class="muted">Loading…</span>
      {/if}
    {/if}
  </div>
</div>

<style>
  .wide { width: min(760px, calc(100vw - 32px)); max-height: calc(100vh - 48px); overflow: auto; }
  .head { display: flex; align-items: center; gap: 12px; }
  .tabs { display: flex; margin-left: auto; }
  .tabs button { border-radius: 0; margin-left: -1px; }
  .tabs button:first-child { border-radius: var(--radius) 0 0 var(--radius); }
  .tabs button:last-child { border-radius: 0 var(--radius) var(--radius) 0; }
  .tabs button.active { background: var(--accent-soft); border-color: var(--accent); position: relative; }
  .path { font-size: 11px; margin: -4px 0 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  pre { margin: 0; white-space: pre-wrap; font-size: 12px; }
  .err-box p { margin: 6px 0 0; }
  .link { all: unset; color: var(--accent); text-decoration: underline; cursor: pointer; }
</style>
