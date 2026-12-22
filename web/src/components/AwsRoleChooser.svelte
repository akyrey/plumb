<script lang="ts">
  import { onMount, untrack } from 'svelte';
  import { get, put } from '../lib/api';
  import { accountLabel } from '../lib/awsSettings';
  import { session } from '../lib/session.svelte';
  import type { AwsAccount, AwsSessionsView, SSOSettings } from '../lib/types';

  // Picks the account and role (permission set) of an AWS session from what
  // the signed-in user can open, so they need not be typed in beforehand.

  interface Props {
    /** The session the choice is saved to. */
    sessionId: string;
    /** Its current settings, to preselect the account and role in use. */
    current?: SSOSettings;
    /** Called once the choice is saved and plumb has reconnected. */
    onchosen?: () => void;
    oncancel?: () => void;
  }
  let { sessionId, current, onchosen, oncancel }: Props = $props();

  let accounts = $state<AwsAccount[] | null>(null);
  let roles = $state<string[] | null>(null);
  let accountId = $state(untrack(() => current?.accountId ?? ''));
  let roleName = $state(untrack(() => current?.roleName ?? ''));
  let error = $state('');
  let busy = $state(false);
  /** Ignores the roles of an account the user has moved away from. */
  let rolesToken = 0;

  const canSave = $derived(!!accountId && !!roleName && !busy);

  function message(err: unknown): string {
    return err instanceof Error ? err.message : String(err);
  }

  onMount(async () => {
    try {
      accounts = await get<AwsAccount[]>('/api/aws/accounts');
    } catch (err) {
      error = message(err);
      return;
    }
    if (!accounts.some((a) => a.id === accountId)) accountId = accounts.length === 1 ? accounts[0].id : '';
    if (accountId) await loadRoles(accountId, roleName);
  });

  async function loadRoles(id: string, keep = '') {
    const token = ++rolesToken;
    roles = null;
    roleName = '';
    error = '';
    let list: string[];
    try {
      list = await get<string[]>(`/api/aws/accounts/${encodeURIComponent(id)}/roles`);
    } catch (err) {
      if (token === rolesToken) error = message(err);
      return;
    }
    if (token !== rolesToken) return;
    roles = list;
    roleName = list.includes(keep) ? keep : list.length === 1 ? list[0] : '';
  }

  function pickAccount(id: string) {
    accountId = id;
    if (id) void loadRoles(id);
    else roles = null;
  }

  async function save() {
    if (!canSave) return;
    busy = true;
    error = '';
    try {
      await put<AwsSessionsView>(`/api/aws/sessions/${encodeURIComponent(sessionId)}/role`, { accountId, roleName });
    } catch (err) {
      error = message(err);
      busy = false;
      return;
    }
    const account = accounts?.find((a) => a.id === accountId);
    session.notify(`Using ${roleName} in ${account ? accountLabel(account) : accountId}.`);
    await session.reconnect();
    busy = false;
    onchosen?.();
  }
</script>

<form class="chooser" onsubmit={(e) => { e.preventDefault(); void save(); }} data-testid="aws-role-chooser">
  {#if !accounts && !error}
    <span class="muted">Loading your AWS accounts…</span>
  {:else if accounts && accounts.length === 0}
    <span class="muted">Your SSO user has no AWS accounts assigned. Ask your AWS administrator for access.</span>
  {:else if accounts}
    <label>
      <span class="muted">Account</span>
      <select value={accountId} onchange={(e) => pickAccount(e.currentTarget.value)} disabled={busy} data-testid="aws-account-select">
        {#if !accountId}<option value="" disabled>Choose an account…</option>{/if}
        {#each accounts as a (a.id)}
          <option value={a.id}>{accountLabel(a)}</option>
        {/each}
      </select>
    </label>
    <label>
      <span class="muted">Role</span>
      <select bind:value={roleName} disabled={busy || !roles?.length} data-testid="aws-role-select">
        {#if !accountId}
          <option value="">Choose an account first</option>
        {:else if !roles}
          <option value="">Loading…</option>
        {:else if roles.length === 0}
          <option value="">No roles in this account</option>
        {:else}
          {#if !roleName}<option value="" disabled>Choose a role…</option>{/if}
          {#each roles as r (r)}<option value={r}>{r}</option>{/each}
        {/if}
      </select>
    </label>
    <button type="submit" class="primary" disabled={!canSave} data-testid="aws-role-save">{busy ? 'Switching…' : 'Use this role'}</button>
  {/if}
  {#if oncancel}<button type="button" class="ghost" onclick={oncancel} disabled={busy}>Cancel</button>{/if}
  {#if error}<span class="error">{error}</span>{/if}
</form>

<style>
  .chooser { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; margin-top: 8px; }
  label { display: flex; align-items: center; gap: 6px; min-width: 0; }
  select { max-width: 320px; }
  .error { color: var(--danger); flex-basis: 100%; }
</style>
