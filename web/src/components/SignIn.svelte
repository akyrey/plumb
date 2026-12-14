<script lang="ts">
  import { onDestroy } from 'svelte';
  import { get, post } from '../lib/api';
  import { session } from '../lib/session.svelte';
  import { openExternal } from '../lib/shell';
  import type { LoginStatus } from '../lib/types';

  /** How often to ask the server whether the sign-in was approved. */
  const POLL_MS = 2000;

  let status = $state<LoginStatus>({ state: 'idle' });
  let error = $state('');
  let busy = $state(false);
  let timer: ReturnType<typeof setTimeout> | undefined;

  function message(err: unknown): string {
    return err instanceof Error ? err.message : String(err);
  }

  async function start() {
    busy = true;
    error = '';
    clearTimeout(timer);
    try {
      status = await post<LoginStatus>('/api/auth/login', {});
      // Popup blockers may refuse this (it follows an await): the link below stays available.
      if (status.verificationUrl) openVerification(status.verificationUrl);
      timer = setTimeout(poll, POLL_MS);
    } catch (err) {
      error = message(err);
    } finally {
      busy = false;
    }
  }

  function openVerification(url: string, e?: MouseEvent) {
    e?.preventDefault();
    openExternal(url).catch((err) => (error = message(err)));
  }

  async function poll() {
    try {
      status = await get<LoginStatus>('/api/auth/login');
    } catch (err) {
      error = message(err);
      return;
    }
    if (status.state === 'pending') {
      timer = setTimeout(poll, POLL_MS);
    } else if (status.state === 'signed_in') {
      await session.reconnect();
    } else if (status.state === 'failed') {
      error = status.error ?? 'Sign-in failed.';
    }
  }

  onDestroy(() => clearTimeout(timer));
</script>

<div class="signin" data-testid="sso-signin">
  {#if status.state === 'pending'}
    <span>
      Approve the request in the AWS page that just opened
      (<a
        href={status.verificationUrl}
        target="_blank"
        rel="noopener noreferrer"
        onclick={(e) => status.verificationUrl && openVerification(status.verificationUrl, e)}>open it again</a
      >) and check it shows the code
      <code class="code">{status.userCode}</code>. Waiting…
    </span>
    <button class="ghost" onclick={start} disabled={busy}>Start over</button>
  {:else if status.state === 'signed_in'}
    <span>Signed in. Loading…</span>
  {:else}
    <button class="primary" onclick={start} disabled={busy} data-testid="sso-signin-button">Sign in with AWS SSO</button>
  {/if}
  {#if error}<span class="error">{error}</span>{/if}
</div>

<style>
  .signin { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; margin-top: 8px; }
  .code { font-weight: 700; letter-spacing: 0.05em; }
  .error { color: var(--danger); }
</style>
