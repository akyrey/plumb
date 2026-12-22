<script lang="ts">
  import { draftOf, draftsProblems, logSourceOf, type SourceDraft } from '../lib/logSources';
  import { session } from '../lib/session.svelte';
  import LogSourcesEditor from './LogSourcesEditor.svelte';
  import {
    appNames,
    environmentNameProblem,
    environmentNames,
    MAX_REQUEST_SET_CAP,
    settingsProblems,
    withNewPattern,
    withOverride,
    withoutOverride,
    withPattern,
    withPatternMoved,
    withoutPattern,
    type TeamSettings,
  } from '../lib/teamConfig';

  interface Props {
    initial: TeamSettings;
    busy: boolean;
    /** Shows the values without letting them be changed (a team config from git). */
    readOnly?: boolean;
    onsave: (s: TeamSettings) => void;
    oncancel: () => void;
  }
  let { initial, busy, readOnly = false, onsave, oncancel }: Props = $props();

  // A copy the form edits; the parent remounts the form after a save.
  // svelte-ignore state_referenced_locally
  let s = $state<TeamSettings>($state.snapshot(initial));
  // svelte-ignore state_referenced_locally
  let sources = $state<SourceDraft[]>((initial.logSources ?? []).map((src) => draftOf(src, true)));
  let tried = $state(false);

  const catalog = $derived(session.boot?.catalog);
  const envs = $derived(environmentNames(catalog, s));
  const apps = $derived(appNames(catalog, s));
  // An older server sends no Log Sources: leave them alone then.
  const next = $derived<TeamSettings>({ ...s, logSources: initial.logSources ? sources.map(logSourceOf) : null });
  const problems = $derived([...settingsProblems(s), ...(initial.logSources ? draftsProblems(sources) : [])]);
  const changed = $derived(JSON.stringify(next) !== JSON.stringify($state.snapshot(initial)));
  const found = $derived(new Set(catalog?.environments.map((e) => e.name) ?? []));

  let newEnv = $state('');
  let newEnvTried = $state(false);
  const newEnvProblem = $derived(environmentNameProblem(newEnv, envs));

  function addEnvironment() {
    newEnvTried = true;
    if (newEnvProblem) return;
    s = withOverride(s, 'environments', newEnv.trim(), {});
    newEnv = '';
    newEnvTried = false;
  }

  function onNewEnvKey(e: KeyboardEvent) {
    if (e.key !== 'Enter') return;
    e.preventDefault(); // add the Environment, don't submit the form
    addEnvironment();
  }

  function removeTitle(name: string): string {
    if (!(name in (s.environments ?? {}))) return `${name} has no entry in plumb.yaml: tick Hidden to leave it out`;
    return found.has(name)
      ? `Remove ${name} from plumb.yaml. plumb still finds its log groups in AWS: tick Hidden to leave it out instead`
      : `Remove ${name} from plumb.yaml`;
  }

  function submit(e: SubmitEvent) {
    e.preventDefault();
    if (readOnly) return;
    tried = true;
    if (problems.length) return;
    onsave($state.snapshot(next));
  }
</script>

<form class="form" onsubmit={submit} novalidate data-testid="team-config-form">
  <!-- A disabled fieldset disables every control inside it. -->
  <fieldset class="whole" disabled={readOnly}>
  <fieldset>
    <legend>Log groups</legend>
    <div class="patterns">
      <span class="caption">Log group patterns</span>
      <table>
        <thead><tr><th>Pattern</th><th>App name</th><th><span class="sr-only">Order and remove</span></th></tr></thead>
        <tbody>
          {#each s.logGroupPatterns as p, i (i)}
            <tr data-testid="cfg-pattern-row">
              <td><input class="mono" value={p.pattern} placeholder={'/{env}/services/{app}'} oninput={(e) => (s = withPattern(s, i, { pattern: e.currentTarget.value }))} aria-label="Log group pattern {i + 1}" data-testid="cfg-pattern" /></td>
              <td><input class="mono" value={p.app ?? ''} placeholder={'{app}'} oninput={(e) => (s = withPattern(s, i, { app: e.currentTarget.value }))} aria-label="App name for pattern {i + 1}" data-testid="cfg-pattern-app" /></td>
              <td class="center nowrap">
                <button type="button" class="ghost x" disabled={i === 0} title="Move up" aria-label="Move pattern {i + 1} up" onclick={() => (s = withPatternMoved(s, i, -1))}>↑</button>
                <button type="button" class="ghost x" disabled={i === s.logGroupPatterns.length - 1} title="Move down" aria-label="Move pattern {i + 1} down" onclick={() => (s = withPatternMoved(s, i, 1))}>↓</button>
                <button type="button" class="ghost x" disabled={s.logGroupPatterns.length === 1} title="Remove this pattern" aria-label="Remove pattern {i + 1}" onclick={() => (s = withoutPattern(s, i))} data-testid="cfg-pattern-remove">✕</button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
      <div><button type="button" onclick={() => (s = withNewPattern(s))} data-testid="cfg-pattern-add">Add pattern</button></div>
      <small class="muted">
        Where plumb finds the Apps' logs. Each pattern contains <code>{'{app}'}</code>; one without <code>{'{env}'}</code>, such as
        <code>{'/global/{app}'}</code>, is shared by every Environment. A log group belongs to the first pattern that matches it.
        <em>App name</em> renames the Apps a pattern finds, such as <code>{'{app}-worker'}</code>, to keep them apart from same-named Apps of another pattern.
      </small>
    </div>
    <label>
      <span>Region</span>
      <input class="mono" bind:value={s.region} placeholder="the AWS session's region" data-testid="cfg-region" />
      <small class="muted">Region of the log groups. Leave empty to use the AWS session's region.</small>
    </label>
  </fieldset>

  <fieldset>
    <legend>Guardrails</legend>
    <div class="grid3">
      <label>
        <span>Default range</span>
        <input class="mono" bind:value={s.guardrails.defaultRange} placeholder="1h" data-testid="cfg-default-range" />
      </label>
      <label>
        <span>Confirm ranges over</span>
        <input class="mono" bind:value={s.guardrails.confirmRangeOver} placeholder="7d" data-testid="cfg-confirm-range" />
      </label>
      <label>
        <span>Request Set cap</span>
        <input type="number" min="1" max={MAX_REQUEST_SET_CAP} step="1" bind:value={s.guardrails.requestSetCap} data-testid="cfg-cap" />
      </label>
    </div>
    <small class="muted">Durations like <code>30m</code>, <code>1h</code> or <code>7d</code>. plumb asks before running a production query over a longer range.</small>
  </fieldset>

  <fieldset>
    <legend>Environments</legend>
    {#if envs.length}
      <table>
        <thead><tr><th>Name</th><th>Label</th><th>Order</th><th title="Show a red banner and ask before long queries">Production</th><th title="Leave it out of the Environment selector">Hidden</th><th><span class="sr-only">Remove</span></th></tr></thead>
        <tbody>
          {#each envs as name (name)}
            {@const o = s.environments?.[name] ?? {}}
            <tr>
              <td class="mono">{name}</td>
              <td><input value={o.label ?? ''} placeholder={name} oninput={(e) => (s = withOverride(s, 'environments', name, { label: e.currentTarget.value }))} aria-label="Label of {name}" /></td>
              <td><input class="order" type="number" step="1" value={o.order ?? ''} oninput={(e) => (s = withOverride(s, 'environments', name, { order: e.currentTarget.valueAsNumber || 0 }))} aria-label="Order of {name}" /></td>
              <td class="center"><input type="checkbox" checked={!!o.danger} onchange={(e) => (s = withOverride(s, 'environments', name, { danger: e.currentTarget.checked }))} aria-label="{name} is production" /></td>
              <td class="center"><input type="checkbox" checked={!!o.hidden} onchange={(e) => (s = withOverride(s, 'environments', name, { hidden: e.currentTarget.checked }))} aria-label="Hide {name}" /></td>
              <td class="center">
                <button type="button" class="ghost x" disabled={!(name in (s.environments ?? {}))} title={removeTitle(name)} aria-label="Remove {name}" onclick={() => (s = withoutOverride(s, 'environments', name))} data-testid="cfg-env-remove">✕</button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    {:else}
      <p class="muted small">No Environments found yet: sign in to AWS to list them, or add one below.</p>
    {/if}
    <div class="add">
      <input class="mono" bind:value={newEnv} onkeydown={onNewEnvKey} placeholder="e.g. qa" aria-label="New Environment name" aria-invalid={newEnvTried && !!newEnvProblem} data-testid="cfg-env-new" />
      <button type="button" onclick={addEnvironment} data-testid="cfg-env-add">Add Environment</button>
    </div>
    {#if newEnvTried && newEnvProblem}
      <small class="err" data-testid="cfg-env-problem">{newEnvProblem}</small>
    {:else}
      <small class="muted">The name as it appears in <code>{'{env}'}</code> of the log group names. An Environment shows up in the selector once plumb finds its log groups.</small>
    {/if}
  </fieldset>

  <fieldset>
    <legend>Apps</legend>
    {#if apps.length}
      <div class="apps">
        <table>
          <thead><tr><th>Name</th><th>Label</th><th>Hidden</th></tr></thead>
          <tbody>
            {#each apps as name (name)}
              {@const o = s.apps?.[name] ?? {}}
              <tr>
                <td class="mono">{name}</td>
                <td><input value={o.label ?? ''} placeholder={name} oninput={(e) => (s = withOverride(s, 'apps', name, { label: e.currentTarget.value }))} aria-label="Label of {name}" /></td>
                <td class="center"><input type="checkbox" checked={!!o.hidden} onchange={(e) => (s = withOverride(s, 'apps', name, { hidden: e.currentTarget.checked }))} aria-label="Hide {name}" /></td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {:else}
      <p class="muted small">No Apps found yet: sign in to AWS to list them.</p>
    {/if}
  </fieldset>

  {#if initial.logSources}
    <fieldset>
      <legend>Log Sources</legend>
      <LogSourcesEditor drafts={sources} onchange={(d) => (sources = d)} />
    </fieldset>
  {/if}

  {#if tried && problems.length}
    <div class="err-box" data-testid="cfg-problems"><ul>{#each problems as p (p)}<li>{p}</li>{/each}</ul></div>
  {/if}

  </fieldset>

  <div class="buttons">
    <button type="button" onclick={oncancel} disabled={busy}>Close</button>
    {#if !readOnly}
      <button type="submit" class="primary" disabled={busy || !changed} data-testid="cfg-save">{busy ? 'Saving…' : 'Save to plumb.yaml'}</button>
    {/if}
  </div>
</form>

<style>
  .whole { all: unset; display: contents; }
  .form { display: flex; flex-direction: column; gap: 12px; }
  fieldset { border: 1px solid var(--border); border-radius: var(--radius); padding: 8px 12px 10px; margin: 0; display: flex; flex-direction: column; gap: 8px; }
  legend { font-weight: 600; padding: 0 4px; }
  label { display: flex; flex-direction: column; gap: 3px; }
  label > span { font-size: 12px; color: var(--muted); }
  small, .small { font-size: 11px; }
  .grid3 { display: grid; grid-template-columns: repeat(3, 1fr); gap: 8px; }
  .grid3 input { width: 100%; }
  table { width: 100%; border-collapse: collapse; font-size: 12px; }
  th { text-align: left; font-weight: 600; color: var(--muted); padding: 2px 6px; }
  td { padding: 2px 6px; }
  td input:not([type='checkbox']) { width: 100%; padding: 2px 6px; }
  .order { max-width: 72px; }
  .x { padding: 0 6px; }
  .add { display: flex; gap: 6px; }
  .add input { flex: 1; min-width: 0; }
  .err { color: var(--danger); }
  .sr-only { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
  .center { text-align: center; }
  .nowrap { white-space: nowrap; }
  .patterns { display: flex; flex-direction: column; gap: 4px; }
  .caption { font-size: 12px; color: var(--muted); }
  .apps { max-height: 220px; overflow: auto; }
  .err-box ul { margin: 0; padding-left: 18px; }
  p { margin: 0; }
  @media (max-width: 520px) { .grid3 { grid-template-columns: 1fr; } }
</style>
