<script lang="ts">
  import { session } from '../lib/session.svelte';
  import AwsRoleChooser from './AwsRoleChooser.svelte';
  import type { AwsSessionsView } from '../lib/types';
  import { get } from '../lib/api';
  import { onMount } from 'svelte';

  // Changes the account and role of the session in use, from the ☁ menu.

  let view = $state<AwsSessionsView | null>(null);
  let error = $state('');
  const active = $derived(view?.sessions.find((s) => s.id === view?.active));

  onMount(async () => {
    try {
      view = await get<AwsSessionsView>('/api/aws/sessions');
    } catch (err) {
      error = err instanceof Error ? err.message : String(err);
    }
  });

  function close() {
    session.roleChooserOpen = false;
  }

  function onKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape') close();
  }
</script>

<svelte:window onkeydown={onKeydown} />

<div class="modal-backdrop">
  <div class="modal" role="dialog" aria-modal="true" aria-labelledby="aws-role-title" data-testid="aws-role-dialog">
    <h3 id="aws-role-title">Account and role{#if active} of "{active.alias}"{/if}</h3>
    {#if error}
      <div class="err-box">{error}</div>
      <div class="buttons"><button onclick={close}>Close</button></div>
    {:else if !view}
      <span class="muted">Loading…</span>
    {:else if !active}
      <p class="muted">No AWS session is in use.</p>
      <div class="buttons"><button onclick={close}>Close</button></div>
    {:else}
      <p class="muted intro">Accounts and roles your SSO user can open. The choice is saved with the session.</p>
      <AwsRoleChooser sessionId={active.id} current={active.settings.sso} onchosen={close} oncancel={close} />
    {/if}
  </div>
</div>

<style>
  .intro { font-size: 12px; }
</style>
