<script lang="ts">
  import { onMount } from 'svelte';
  import { del, get, post, put } from '../lib/api';
  import { describeSettings } from '../lib/awsSettings';
  import { session } from '../lib/session.svelte';
  import type { AwsSession, AwsSessionsView, AwsSettings } from '../lib/types';
  import AwsSessionForm from './AwsSessionForm.svelte';

  /** The list, or the form for a new (null) or existing session. */
  type Mode = { kind: 'list' } | { kind: 'edit'; session: AwsSession | null };

  let view = $state<AwsSessionsView | null>(null);
  let mode = $state<Mode>({ kind: 'list' });
  let loadError = $state('');
  let actionError = $state('');
  let busy = $state(false);
  let confirmDelete = $state<string | null>(null);

  function message(err: unknown): string {
    return err instanceof Error ? err.message : String(err);
  }

  onMount(async () => {
    try {
      view = await get<AwsSessionsView>('/api/aws/sessions');
      if (view.sessions.length === 0) mode = { kind: 'edit', session: null };
    } catch (err) {
      loadError = message(err);
    }
  });

  function close() {
    session.awsSettingsOpen = false;
  }

  /** Runs a change; reconnects when the session in use changed. */
  async function change(request: () => Promise<AwsSessionsView>, done: string) {
    busy = true;
    actionError = '';
    const before = view?.active;
    const beforeSettings = view?.sessions.find((s) => s.id === before)?.settings;
    try {
      view = await request();
      mode = { kind: 'list' };
      confirmDelete = null;
      session.notify(done);
      const after = view.sessions.find((s) => s.id === view?.active)?.settings;
      if (view.active !== before || JSON.stringify(after) !== JSON.stringify(beforeSettings)) {
        await session.reconnect();
      }
    } catch (err) {
      actionError = message(err);
    } finally {
      busy = false;
    }
  }

  function save(alias: string, settings: AwsSettings, activate: boolean) {
    if (mode.kind !== 'edit') return;
    const editing = mode.session;
    const body = { alias, settings, activate };
    change(
      () => (editing ? put<AwsSessionsView>(`/api/aws/sessions/${editing.id}`, body) : post<AwsSessionsView>('/api/aws/sessions', body)),
      editing ? `Saved "${alias}".` : `Created "${alias}".`,
    );
  }

  function use(s: AwsSession) {
    change(() => post<AwsSessionsView>(`/api/aws/sessions/${s.id}/activate`, {}), `Using "${s.alias}".`);
  }

  function remove(s: AwsSession) {
    change(() => del<AwsSessionsView>(`/api/aws/sessions/${s.id}`), `Deleted "${s.alias}".`);
  }

  function onKeydown(e: KeyboardEvent) {
    if (e.key !== 'Escape' || busy) return;
    if (mode.kind === 'edit' && view?.sessions.length) mode = { kind: 'list' };
    else close();
  }
</script>

<svelte:window onkeydown={onKeydown} />

<div class="modal-backdrop">
  <div class="modal" role="dialog" aria-modal="true" aria-labelledby="aws-sessions-title" data-testid="aws-sessions">
    <h3 id="aws-sessions-title">
      {#if mode.kind === 'edit'}{mode.session ? `Edit "${mode.session.alias}"` : 'New AWS session'}{:else}AWS sessions{/if}
    </h3>
    {#if loadError}
      <div class="err-box">{loadError}</div>
      <div class="buttons"><button onclick={close}>Close</button></div>
    {:else if !view}
      <span class="muted">Loading…</span>
    {:else if mode.kind === 'edit'}
      <AwsSessionForm
        session={mode.session ?? undefined}
        template={view.sessions.find((s) => s.readOnly)?.settings}
        sessions={view.sessions}
        active={!!mode.session && mode.session.id === view.active}
        {busy}
        error={actionError}
        onsave={save}
        oncancel={() => { actionError = ''; if (view?.sessions.length) mode = { kind: 'list' }; else close(); }}
      />
    {:else}
      <p class="muted intro">Pick the AWS account and role plumb reads logs with. Sessions are kept in your local plumb database.</p>
      <ul class="sessions" data-testid="aws-session-list">
        {#each view.sessions as s (s.id)}
          {@const isActive = s.id === view.active}
          <li class:active={isActive} data-testid="aws-session">
            <span class="dot" class:on={isActive} aria-hidden="true"></span>
            <div class="info">
              <div class="alias">{s.alias}{#if isActive}<span class="badge">in use</span>{/if}</div>
              <div class="muted small mono">{describeSettings(s.settings)}</div>
              <div class="muted small url" title={s.settings.sso.startUrl}>{s.settings.sso.startUrl}</div>
            </div>
            <div class="actions">
              {#if confirmDelete === s.id}
                <span class="small">Delete?</span>
                <button class="danger" onclick={() => remove(s)} disabled={busy} data-testid="aws-delete-confirm">Delete</button>
                <button onclick={() => (confirmDelete = null)} disabled={busy}>Keep</button>
              {:else}
                {#if !isActive}<button class="primary" onclick={() => use(s)} disabled={busy} data-testid="aws-use">Use</button>{/if}
                {#if s.readOnly}
                  <span class="muted small" title="Edit the sso section of plumb.yaml to change it">from plumb.yaml</span>
                {:else}
                  <button class="ghost" onclick={() => { actionError = ''; mode = { kind: 'edit', session: s }; }} disabled={busy} data-testid="aws-edit">Edit</button>
                  <button class="ghost" onclick={() => (confirmDelete = s.id)} disabled={busy} aria-label="Delete {s.alias}" data-testid="aws-delete">Delete</button>
                {/if}
              {/if}
            </div>
          </li>
        {/each}
      </ul>
      {#if actionError}<div class="err-box">{actionError}</div>{/if}
      <div class="buttons">
        <button class="ghost left" onclick={() => { actionError = ''; mode = { kind: 'edit', session: null }; }} disabled={busy} data-testid="aws-new">+ New session</button>
        <button onclick={close} disabled={busy}>Close</button>
      </div>
    {/if}
  </div>
</div>

<style>
  .intro { font-size: 12px; }
  .sessions { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 6px; max-height: 50vh; overflow: auto; }
  li {
    display: flex; align-items: center; gap: 10px; padding: 8px 10px;
    border: 1px solid var(--border); border-radius: var(--radius); background: var(--panel-2);
  }
  li.active { border-color: var(--accent); }
  .dot { width: 8px; height: 8px; border-radius: 50%; background: var(--border); flex-shrink: 0; }
  .dot.on { background: var(--ok); }
  .info { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 1px; }
  .alias { font-weight: 600; display: flex; align-items: center; gap: 6px; }
  .badge { font-size: 10px; font-weight: 600; color: var(--accent); background: var(--accent-soft); padding: 1px 6px; border-radius: 999px; }
  .small { font-size: 11px; }
  .url { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .actions { display: flex; align-items: center; gap: 6px; flex-shrink: 0; flex-wrap: wrap; justify-content: flex-end; }
  .left { margin-right: auto; }
  @media (max-width: 480px) {
    li { flex-wrap: wrap; }
    .actions { width: 100%; }
  }
</style>
