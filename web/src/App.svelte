<script lang="ts">
  import { onMount } from 'svelte';
  import { session } from './lib/session.svelte';
  import Header from './components/Header.svelte';
  import Sidebar from './components/Sidebar.svelte';
  import Breadcrumbs from './components/Breadcrumbs.svelte';
  import TabBar from './components/TabBar.svelte';
  import StepEditor from './components/StepEditor.svelte';
  import Histogram from './components/Histogram.svelte';
  import Results from './components/Results.svelte';
  import LiveTail from './components/LiveTail.svelte';
  import ValueMenu from './components/ValueMenu.svelte';
  import Overlays from './components/Overlays.svelte';
  import SignIn from './components/SignIn.svelte';
  import AwsRoleChooser from './components/AwsRoleChooser.svelte';
  import AwsRoleDialog from './components/AwsRoleDialog.svelte';
  import Splitter from './components/Splitter.svelte';
  import AwsSessionsDialog from './components/AwsSessionsDialog.svelte';
  import TeamConfigDialog from './components/TeamConfigDialog.svelte';
  import Board from './components/Board.svelte';
  import Profile from './components/Profile.svelte';
  import CommandPalette from './components/CommandPalette.svelte';
  import { layout } from './lib/layout.svelte';
  import { installShortcuts } from './lib/shortcuts';
  import { isDesktop } from './lib/shell';

  let sidebarEl: HTMLDivElement | undefined = $state();
  let editorEl: HTMLDivElement | undefined = $state();
  let tailEl: HTMLDivElement | undefined = $state();

  onMount(() => {
    session.init();
    return installShortcuts(
      window,
      {
        closeStep: () => session.closeStep(),
        newQuery: () => session.newQuery(),
        palette: () => (session.paletteOpen = !!session.trail),
        configSource: () => session.openTeamConfig('source'),
      },
      isDesktop(),
    );
  });

  const boot = $derived(session.boot);
  const credentialsProblem = $derived(
    boot?.identityError?.code === 'credentials' || boot?.catalogError?.code === 'credentials',
  );
  const board = $derived(session.step?.mode === 'board' ? session.boot?.config.board : undefined);
  const profiles = $derived(session.step?.mode === 'profile' ? session.boot?.config.profiles : undefined);
  const roleNotChosen = $derived(
    boot?.identityError?.code === 'role_not_chosen' || boot?.catalogError?.code === 'role_not_chosen',
  );
  const notConfigured = $derived(
    boot?.identityError?.code === 'not_configured' || boot?.catalogError?.code === 'not_configured',
  );
</script>

<div class="app" class:danger={session.danger}>
  {#if session.danger}
    <div class="prod-banner" role="alert">
      PRODUCTION: {session.environment?.label} · queries here scan production logs
    </div>
  {/if}
  {#if !boot}
    <div class="center">
      {#if session.bootError}
        <div class="err-box">{session.bootError}</div>
      {:else}
        <span class="muted">Loading…</span>
      {/if}
    </div>
  {:else}
    <Header />
    {#if boot.configSource?.startError}
      <div class="warn-box banner" data-testid="config-source-error">
        <strong>The chosen team config could not be loaded, so plumb's own is in use.</strong>
        <button class="ghost" onclick={() => session.openTeamConfig('source')}>Check team config source</button>
        <pre class="mono">{boot.configSource.startError}</pre>
      </div>
    {/if}
    {#if boot.configError}
      <div class="warn-box banner">
        <strong>Team config has errors, so the last valid version is still in use.</strong>
        <pre class="mono">{boot.configError}</pre>
      </div>
    {/if}
    {#if boot.catalog?.warnings?.length}
      <div class="warn-box banner" data-testid="catalog-warnings">
        <strong>Some log groups were left out: their App name is already taken.</strong>
        <button class="ghost" onclick={() => session.openTeamConfig('settings')}>Edit log group patterns</button>
        <pre class="mono">{boot.catalog.warnings.join('\n')}</pre>
      </div>
    {/if}
    {#if notConfigured}
      <div class="warn-box banner" data-testid="aws-not-configured">
        <strong>Add an AWS session:</strong> plumb needs your SSO start URL and region to sign in.
        {#if boot.canConfigure}
          <button class="primary" onclick={() => (session.awsSettingsOpen = true)}>Add AWS session</button>
        {/if}
      </div>
    {:else if roleNotChosen && boot.awsSession}
      <div class="warn-box banner" data-testid="aws-role-not-chosen">
        <strong>Signed in.</strong> Choose the AWS account and role to read logs with:
        {#key boot.awsSession.id}<AwsRoleChooser sessionId={boot.awsSession.id} />{/key}
      </div>
    {:else if boot.identityError || boot.catalogError}
      <div class="err-box banner">
        <strong>{credentialsProblem ? 'AWS sign-in' : 'AWS error'}:</strong>
        {boot.identityError?.message ?? boot.catalogError?.message}
        <button onclick={() => session.reconnect()}>Retry</button>
        {#if credentialsProblem && boot.canSignIn}<SignIn />{/if}
        {#if boot.canConfigure}
          <button class="ghost" onclick={() => (session.awsSettingsOpen = true)}>Check AWS session</button>
        {/if}
      </div>
    {/if}
    <div class="body">
      <div class="side" bind:this={sidebarEl}><Sidebar /></div>
      {#if !layout.collapsed('sidebar')}
        <Splitter panel="sidebar" axis="x" label="Resize sidebar" measure={() => sidebarEl?.offsetWidth ?? 260} />
      {/if}
      <main>
        {#if session.trail}
          <TabBar />
          <Breadcrumbs />
          {#if board}
            <Board {board} />
          {:else if profiles}
            <Profile {profiles} />
          {:else}
            <div class="slot" bind:this={editorEl}><StepEditor /></div>
            {#if !layout.collapsed('editor')}
              <Splitter panel="editor" axis="y" label="Resize query editor" measure={() => editorEl?.offsetHeight ?? 200} />
            {/if}
            {#if session.step?.mode !== 'jobs'}
              <Histogram />
              {#if !layout.collapsed('histogram')}
                <Splitter panel="histogram" axis="y" label="Resize histogram" measure={() => 110} />
              {/if}
            {/if}
            <Results />
            {#if session.tailOpen}
              {#if !layout.collapsed('tail')}
                <Splitter panel="tail" axis="y" invert label="Resize Live Tail" measure={() => tailEl?.offsetHeight ?? 280} />
              {/if}
              <div class="slot" bind:this={tailEl}><LiveTail /></div>
            {/if}
          {/if}
        {:else if boot.catalog}
          <div class="err-box">
            No log groups match the log group patterns in this account/region. Check
            <code>logGroupPatterns</code> and <code>region</code> in plumb.yaml, or
            <button class="link" onclick={() => session.openTeamConfig('source')}>use your team's config</button>.
          </div>
        {/if}
      </main>
    </div>
  {/if}
  <ValueMenu />
  <Overlays />
  {#if session.awsSettingsOpen}<AwsSessionsDialog />{/if}
  {#if session.roleChooserOpen}<AwsRoleDialog />{/if}
  {#if session.teamConfigOpen}<TeamConfigDialog />{/if}
  {#if session.paletteOpen}<CommandPalette />{/if}
</div>

<style>
  .app { display: flex; flex-direction: column; height: 100%; border-top: 3px solid transparent; }
  .app.danger { border-top-color: var(--danger); }
  .prod-banner {
    background: var(--danger); color: #fff; font-weight: 600; text-align: center;
    padding: 2px 8px; font-size: 12px; letter-spacing: 0.02em;
  }
  .center { display: grid; place-items: center; height: 100%; }
  .banner { margin: 8px 12px 0; }
  .banner pre { margin: 6px 0 0; white-space: pre-wrap; }
  .body { flex: 1; display: flex; min-height: 0; }
  .side { display: flex; flex-shrink: 0; min-height: 0; }
  main { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 8px; padding: 10px 12px; overflow: auto; }
  .slot { display: flex; flex-direction: column; flex-shrink: 0; min-height: 0; }
  .link { all: unset; color: var(--accent); text-decoration: underline; cursor: pointer; }
</style>
