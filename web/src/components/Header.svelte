<script lang="ts">
  import { session } from '../lib/session.svelte';
  import { withContext } from '../lib/trail';
  import AppsPicker from './AppsPicker.svelte';
  import AwsSessionPicker from './AwsSessionPicker.svelte';
  import RangePicker from './RangePicker.svelte';
  import SettingsMenu from './SettingsMenu.svelte';
  import { post } from '../lib/api';

  const boot = $derived(session.boot!);
  const envs = $derived(boot.catalog?.environments ?? []);
  const ctx = $derived(session.trail?.ctx);
  const identity = $derived(boot.identity);
  const roleName = $derived(identity?.arn.split('/').slice(-2, -1)[0] ?? identity?.arn ?? '');

  let signOutError = $state('');

  async function signOut() {
    signOutError = '';
    try {
      await post('/api/auth/logout', {});
    } catch (err) {
      signOutError = err instanceof Error ? err.message : String(err);
      return;
    }
    await session.reconnect();
  }

  function setEnv(name: string) {
    // Apps differ per Environment: keep the ones that also exist in the new one.
    const env = envs.find((e) => e.name === name);
    const apps = (ctx?.apps ?? []).filter((a) => env?.apps.some((x) => x.name === a));
    session.update((t) => withContext(t, { env: name, apps }));
  }
</script>

<header>
  <div class="brand"><span class="logo">⟂</span> plumb<span class="version" title="plumb version" data-testid="version">{boot.version}</span></div>
  {#if ctx}
    <label class="env" class:danger={session.danger}>
      <span class="muted">Environment</span>
      <select value={ctx.env} onchange={(e) => setEnv(e.currentTarget.value)} data-testid="env-select">
        {#each envs as env (env.name)}
          <option value={env.name}>{env.label}{env.danger ? ' ⚠' : ''}</option>
        {/each}
      </select>
    </label>
    <AppsPicker />
    <RangePicker />
  {/if}
  <div class="spacer"></div>
  {#if ctx}
    <button class="ghost" title="Search queries, Trails and History, or look up a value (⌘K / Ctrl+K)" onclick={() => (session.paletteOpen = true)} data-testid="open-palette">Search <kbd>⌘K</kbd></button>
  {/if}
  {#if identity}
    <span class="identity" title={identity.arn}>
      <span class="dot ok"></span>{roleName} · {identity.account} · {identity.region}
    </span>
    {#if boot.canSignIn}
      <button class="ghost" title="Sign out of AWS SSO and remove the session from your keychain" onclick={signOut} data-testid="sso-signout">Sign out</button>
    {/if}
  {:else}
    <span class="identity"><span class="dot bad"></span>not signed in</span>
  {/if}
  {#if signOutError}<span class="identity" title={signOutError}><span class="dot bad"></span>sign-out failed</span>{/if}
  {#if boot.canConfigure}<AwsSessionPicker />{/if}
  <SettingsMenu />
</header>

<style>
  header {
    display: flex; align-items: center; gap: 12px; padding: 8px 12px;
    background: var(--panel); border-bottom: 1px solid var(--border); flex-wrap: wrap;
  }
  .brand { font-weight: 700; font-size: 15px; display: flex; align-items: center; gap: 4px; }
  .logo { color: var(--accent); }
  .version { margin-left: 4px; font-size: 11px; font-weight: 400; color: var(--muted); }
  label.env { display: flex; align-items: center; gap: 6px; }
  label.env.danger select { border-color: var(--danger); background: var(--danger); color: #fff; font-weight: 600; }
  .spacer { flex: 1; }
  .identity { font-size: 12px; color: var(--muted); display: flex; align-items: center; gap: 6px; }
  .dot { width: 8px; height: 8px; border-radius: 50%; display: inline-block; }
  .dot.ok { background: var(--ok); }
  .dot.bad { background: var(--danger); }
</style>
