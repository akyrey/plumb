<script lang="ts">
  import { get, post } from '../lib/api';
  import { describeSettings } from '../lib/awsSettings';
  import { session } from '../lib/session.svelte';
  import type { AwsSession, AwsSessionsView } from '../lib/types';

  // Header quick switch: pick another AWS Session without opening the
  // sessions dialog. The list is refetched on every open, so edits made in
  // the dialog show up.

  let open = $state(false);
  let view = $state<AwsSessionsView | null>(null);
  let error = $state('');
  let switching = $state('');

  const alias = $derived(session.boot?.awsSession?.alias ?? 'No AWS session');

  function message(err: unknown): string {
    return err instanceof Error ? err.message : String(err);
  }

  async function toggle() {
    if (open) return close();
    // Keep the last list on screen while it refreshes, so the menu does not flicker.
    open = true;
    error = '';
    try {
      view = await get<AwsSessionsView>('/api/aws/sessions');
    } catch (err) {
      error = message(err);
    }
  }

  function close() {
    if (switching) return;
    open = false;
  }

  async function use(s: AwsSession) {
    if (switching || s.id === view?.active) return close();
    switching = s.id;
    error = '';
    try {
      await post<AwsSessionsView>(`/api/aws/sessions/${encodeURIComponent(s.id)}/activate`, {});
    } catch (err) {
      error = message(err);
      return;
    } finally {
      switching = '';
    }
    open = false;
    session.notify(`Using "${s.alias}".`);
    await session.reconnect();
  }

  const activeSession = $derived(view?.sessions.find((x) => x.id === view?.active));
  const canChooseRole = $derived(!!session.boot?.canSignIn && !!activeSession && !activeSession.roleFixed);

  function chooseRole() {
    open = false;
    session.roleChooserOpen = true;
  }

  function manage() {
    open = false;
    session.awsSettingsOpen = true;
  }

  function onKeydown(e: KeyboardEvent) {
    if (open && e.key === 'Escape') close();
  }
</script>

<svelte:window onkeydown={onKeydown} />

<div class="picker">
  <button
    class="ghost trigger"
    title="AWS session in use: click to switch account or role"
    aria-haspopup="true"
    aria-expanded={open}
    onclick={toggle}
    data-testid="aws-session-button"
  >
    <span class="cloud" aria-hidden="true">☁</span><span class="label">{alias}</span> ▾
  </button>
  {#if open}
    <div class="pop" role="dialog" aria-label="Switch AWS session" data-testid="aws-session-menu">
      {#if !view && !error}
        <div class="muted pad">Loading…</div>
      {:else if view}
        {#if view.sessions.length === 0}
          <div class="muted pad">No sessions yet.</div>
        {/if}
        <ul>
          {#each view.sessions as s (s.id)}
            {@const isActive = s.id === view.active}
            <li>
              <button
                class="ghost item"
                class:active={isActive}
                aria-current={isActive ? 'true' : undefined}
                disabled={!!switching}
                onclick={() => use(s)}
                data-testid="aws-session-option"
              >
                <span class="check" aria-hidden="true">{isActive ? '✓' : switching === s.id ? '…' : ''}</span>
                <span class="info">
                  <span class="name">{s.alias}</span>
                  <span class="muted small mono">{describeSettings(s.settings)}</span>
                </span>
              </button>
            </li>
          {/each}
        </ul>
      {/if}
      {#if error}<div class="err-box small">{error}</div>{/if}
      <div class="sep"></div>
      {#if canChooseRole}
        <button class="ghost item manage" onclick={chooseRole} disabled={!!switching} data-testid="aws-choose-role">Change account or role…</button>
      {/if}
      <button class="ghost item manage" onclick={manage} disabled={!!switching} data-testid="aws-session-manage">⚙ Manage sessions…</button>
    </div>
    <button class="backdrop" aria-label="Close" onclick={close}></button>
  {/if}
</div>

<style>
  .picker { position: relative; }
  .trigger { display: flex; align-items: center; gap: 4px; max-width: 240px; }
  .label { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .cloud { color: var(--accent); }
  .pop {
    position: absolute; z-index: 30; top: calc(100% + 4px); right: 0; min-width: 280px; max-width: 360px;
    background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius);
    box-shadow: 0 8px 24px rgb(0 0 0 / 0.15); padding: 6px; max-height: 420px; overflow: auto;
  }
  ul { list-style: none; margin: 0; padding: 0; }
  .item { width: 100%; text-align: left; display: flex; align-items: center; gap: 8px; padding: 5px 6px; }
  .item.active .name { font-weight: 600; }
  .check { width: 12px; flex-shrink: 0; color: var(--accent); }
  .info { display: flex; flex-direction: column; min-width: 0; }
  .name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .small { font-size: 11px; }
  .pad { padding: 6px; }
  .sep { border-top: 1px solid var(--border); margin: 4px 0; }
  .manage { padding-left: 26px; }
  .backdrop { position: fixed; inset: 0; z-index: 20; background: transparent; border: 0; cursor: default; }
</style>
