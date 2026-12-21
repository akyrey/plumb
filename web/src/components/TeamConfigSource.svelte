<script lang="ts">
  import { post, put } from '../lib/api';
  import {
    draftOf,
    KIND_LABELS,
    sameSource,
    sourceOf,
    sourceProblems,
    type ConfigSourceView,
    type SourceDraft,
    type SourceKind,
  } from '../lib/configSource';

  interface Props {
    view: ConfigSourceView;
    /** Called after the source changed or was pulled, with the new view. */
    onchanged: (v: ConfigSourceView, message: string) => Promise<void>;
    oncancel: () => void;
  }
  let { view, onchanged, oncancel }: Props = $props();

  // svelte-ignore state_referenced_locally
  let draft = $state<SourceDraft>(draftOf(view.source));
  let tried = $state(false);
  let busy = $state('');
  let error = $state('');

  const kinds: SourceKind[] = ['managed', 'folder', 'git'];
  const problems = $derived(sourceProblems(draft));
  const unchanged = $derived(sameSource(sourceOf(draft), view.source));

  function message(err: unknown): string {
    return err instanceof Error ? err.message : String(err);
  }

  async function act(label: string, request: () => Promise<ConfigSourceView>, done: (v: ConfigSourceView) => string) {
    busy = label;
    error = '';
    let next: ConfigSourceView;
    try {
      next = await request();
    } catch (err) {
      error = message(err);
      busy = '';
      return;
    }
    try {
      await onchanged(next, done(next));
    } catch (err) {
      // The source did change; only refreshing the page around it failed.
      error = `${done(next)}, but plumb could not reload: ${message(err)}`;
    } finally {
      busy = '';
    }
  }

  function apply(e: SubmitEvent) {
    e.preventDefault();
    tried = true;
    if (problems.length || unchanged) return;
    const source = sourceOf(draft);
    act(
      source.kind === 'git' ? 'Cloning…' : 'Loading…',
      () => put<ConfigSourceView>('/api/config/source', { source }),
      (v) => `Team config now comes from ${v.description}`,
    );
  }

  function pull() {
    act(
      'Pulling…',
      () => post<ConfigSourceView>('/api/config/source/pull', {}),
      (v) => (v.revision ? `Team config pulled: commit ${v.revision}` : 'Team config re-read'),
    );
  }
</script>

<div class="source" data-testid="cfg-source">
  <section class="current">
    <div class="row">
      <strong>In use:</strong>
      <span data-testid="cfg-source-kind">{KIND_LABELS[view.source.kind]}</span>
      {#if view.readOnly}<span class="badge" title="plumb never changes a team config that comes from git">read-only</span>{/if}
      {#if view.revision}<span class="muted mono">@ {view.revision}</span>{/if}
      {#if view.source.kind === 'git'}
        <button class="pull" onclick={pull} disabled={!!busy} data-testid="cfg-source-pull">{busy === 'Pulling…' ? busy : 'Pull latest'}</button>
      {/if}
    </div>
    {#if view.source.kind !== 'managed'}<p class="muted mono small">{view.description}</p>{/if}
    <p class="muted mono small" title="plumb.yaml is read from here">{view.dir}</p>
    {#if view.startError}
      <div class="warn-box" data-testid="cfg-source-start-error">
        <strong>The chosen team config could not be used, so plumb's own is in use:</strong>
        <pre>{view.startError}</pre>
      </div>
    {/if}
    {#if view.syncError}
      <div class="warn-box">
        <strong>The last pull failed; commit {view.revision} is in use:</strong>
        <pre>{view.syncError}</pre>
      </div>
    {/if}
  </section>

  {#if !view.canChange}
    <p class="muted" data-testid="cfg-source-pinned">
      {#if view.pinned}
        plumb was started with <code>--config</code> or <code>$PLUMB_CONFIG</code>, which picks this folder. Start it without them to
        choose the team config here.
      {:else}
        The team config source can't be changed in this mode.
      {/if}
    </p>
    <div class="buttons"><button type="button" onclick={oncancel}>Close</button></div>
  {:else}
    <form onsubmit={apply} novalidate>
      <fieldset class="kinds">
        <legend>Use the team config from</legend>
        {#each kinds as kind (kind)}
          <label class="kind">
            <input type="radio" name="kind" value={kind} bind:group={draft.kind} data-testid="cfg-source-{kind}" />
            <span>
              <strong>{KIND_LABELS[kind]}</strong>
              <span class="muted small">
                {#if kind === 'managed'}
                  A folder plumb keeps for you, started from the example config. Edit it here.
                {:else if kind === 'folder'}
                  A folder with plumb.yaml, such as your clone of the team's repository. plumb edits it; you commit.
                {:else}
                  plumb clones the repository and pulls it on start. Change it with commits, not here.
                {/if}
              </span>
            </span>
          </label>
        {/each}
      </fieldset>

      {#if draft.kind === 'folder'}
        <label>Folder <input class="mono" bind:value={draft.path} placeholder="/Users/me/code/team-config" data-testid="cfg-source-path" /></label>
      {:else if draft.kind === 'git'}
        <label
          >Repository URL <input
            class="mono"
            bind:value={draft.url}
            placeholder="git@github.com:acme/plumb-config.git"
            data-testid="cfg-source-url"
          /></label
        >
        <div class="pair">
          <label>Branch <input class="mono" bind:value={draft.branch} placeholder="default branch" data-testid="cfg-source-branch" /></label>
          <label>Folder in the repository <input class="mono" bind:value={draft.subdir} placeholder="top level" data-testid="cfg-source-subdir" /></label>
        </div>
        <p class="muted small">
          plumb runs your <code>git</code>, so SSH keys and credential helpers work as in the terminal. It never prompts for a password.
        </p>
      {/if}

      {#if tried && problems.length}
        <ul class="err-box problems">{#each problems as p (p)}<li>{p}</li>{/each}</ul>
      {/if}
      {#if error}<div class="err-box" data-testid="cfg-source-error"><pre>{error}</pre></div>{/if}

      <div class="buttons">
        <button type="button" onclick={oncancel} disabled={!!busy}>Close</button>
        <button type="submit" class="primary" disabled={!!busy || unchanged} data-testid="cfg-source-apply"
          >{busy && busy !== 'Pulling…' ? busy : 'Use this team config'}</button
        >
      </div>
    </form>
  {/if}
</div>

<style>
  .source { display: flex; flex-direction: column; gap: 10px; }
  .current { display: flex; flex-direction: column; gap: 4px; }
  .row { display: flex; align-items: center; gap: 8px; }
  .pull { margin-left: auto; }
  .badge { font-size: 11px; border: 1px solid var(--border); border-radius: var(--radius); padding: 0 6px; color: var(--muted); }
  .small { font-size: 11px; margin: 0; overflow-wrap: anywhere; }
  form { display: flex; flex-direction: column; gap: 8px; }
  .kinds { border: 1px solid var(--border); border-radius: var(--radius); padding: 8px 12px 10px; margin: 0; display: flex; flex-direction: column; gap: 8px; }
  .kind { display: flex; gap: 8px; align-items: flex-start; }
  .kind > span { display: flex; flex-direction: column; }
  label:not(.kind) { display: flex; flex-direction: column; gap: 2px; }
  .pair { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
  pre { margin: 4px 0 0; white-space: pre-wrap; font-size: 12px; }
  .problems { margin: 0; padding-left: 24px; }
</style>
