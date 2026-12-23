<script lang="ts">
  import {
    addedSource,
    CONDITION_LABELS,
    movedSource,
    sourceNameProblem,
    type Condition,
    type ConditionKind,
    type SourceDraft,
  } from '../lib/logSources';

  interface Props {
    drafts: SourceDraft[];
    onchange: (drafts: SourceDraft[]) => void;
  }
  let { drafts, onchange }: Props = $props();

  const KINDS = Object.keys(CONDITION_LABELS) as ConditionKind[];

  let newName = $state('');
  let newTried = $state(false);
  const newProblem = $derived(sourceNameProblem(newName, drafts.map((d) => d.name)));

  function update(i: number, patch: Partial<SourceDraft>) {
    onchange(drafts.map((d, j) => (j === i ? { ...d, ...patch } : d)));
  }

  function updateCondition(i: number, k: number, patch: Partial<Condition>) {
    update(i, { conditions: drafts[i].conditions.map((c, j) => (j === k ? { ...c, ...patch } : c)) });
  }

  function addCondition(i: number) {
    update(i, { conditions: [...drafts[i].conditions, { kind: 'equals', path: '', value: '' }] });
  }

  function removeCondition(i: number, k: number) {
    update(i, { conditions: drafts[i].conditions.filter((_, j) => j !== k) });
  }

  function remove(i: number) {
    onchange(drafts.filter((_, j) => j !== i));
  }

  function add() {
    newTried = true;
    if (newProblem) return;
    onchange(addedSource(drafts, newName));
    newName = '';
    newTried = false;
  }

  function onNewKey(e: KeyboardEvent) {
    if (e.key !== 'Enter') return;
    e.preventDefault(); // add the Log Source, don't submit the form
    add();
  }

  function removeTitle(d: SourceDraft): string {
    return d.saved
      ? `Remove ${d.name}. Canonical Fields and queries that use it must stop using it first (edit them in plumb.yaml)`
      : `Remove ${d.name}`;
  }
</script>

<div class="sources" data-testid="cfg-sources">
  {#each drafts as d, i (i)}
    <div class="source" data-testid="cfg-source">
      <div class="head">
        <div class="move">
          <button type="button" class="ghost" disabled={i === 0} title="Check {d.name} earlier" aria-label="Move {d.name} up" onclick={() => onchange(movedSource(drafts, i, -1))}>▲</button>
          <button type="button" class="ghost" disabled={i === drafts.length - 1} title="Check {d.name} later" aria-label="Move {d.name} down" onclick={() => onchange(movedSource(drafts, i, 1))}>▼</button>
        </div>
        <span class="mono name" title={d.saved ? 'Queries and Canonical Fields refer to a Log Source by this name' : undefined}>{d.name}</span>
        <input class="label" value={d.label} placeholder="Label, e.g. {d.name}" oninput={(e) => update(i, { label: e.currentTarget.value })} aria-label="Label of {d.name}" data-testid="cfg-source-label" />
        <button type="button" class="ghost x" title={removeTitle(d)} aria-label="Remove {d.name}" onclick={() => remove(i)} data-testid="cfg-source-remove">✕</button>
      </div>

      <div class="conds">
        <span class="muted small">Matches entries where</span>
        {#each d.conditions as c, k (k)}
          <div class="cond">
            <input class="mono" value={c.path} placeholder="field, e.g. logger or @message" oninput={(e) => updateCondition(i, k, { path: e.currentTarget.value })} aria-label="Field of condition {k + 1} of {d.name}" data-testid="cfg-cond-path" />
            <select value={c.kind} onchange={(e) => updateCondition(i, k, { kind: e.currentTarget.value as ConditionKind })} aria-label="Test of condition {k + 1} of {d.name}" data-testid="cfg-cond-kind">
              {#each KINDS as kind (kind)}<option value={kind}>{CONDITION_LABELS[kind]}</option>{/each}
            </select>
            {#if c.kind === 'present'}
              <span></span>
            {:else}
              <input class="mono" value={c.value} placeholder={c.kind === 'regex' ? 'e.g. (RUNNING|DONE)$' : 'value'} oninput={(e) => updateCondition(i, k, { value: e.currentTarget.value })} aria-label="Value of condition {k + 1} of {d.name}" data-testid="cfg-cond-value" />
            {/if}
            <button type="button" class="ghost x" title="Remove this condition" aria-label="Remove condition {k + 1} of {d.name}" onclick={() => removeCondition(i, k)}>✕</button>
          </div>
        {/each}
        <button type="button" class="ghost add-cond" onclick={() => addCondition(i)} data-testid="cfg-cond-add">+ Condition</button>
      </div>

      <label class="cols">
        <span>Default columns</span>
        <input class="mono" value={d.columns} placeholder="e.g. status, duration" oninput={(e) => update(i, { columns: e.currentTarget.value })} data-testid="cfg-source-columns" />
      </label>
    </div>
  {:else}
    <p class="muted small">No Log Sources: add one below. plumb needs at least one.</p>
  {/each}

  <div class="add">
    <input class="mono" bind:value={newName} onkeydown={onNewKey} placeholder="e.g. jobs" aria-label="New Log Source name" aria-invalid={newTried && !!newProblem} data-testid="cfg-source-new" />
    <button type="button" onclick={add} data-testid="cfg-source-add">Add Log Source</button>
  </div>
  {#if newTried && newProblem}
    <small class="err" data-testid="cfg-source-problem">{newProblem}</small>
  {:else}
    <small class="muted">Order matters: an entry gets the first Log Source whose conditions all hold. A name can't change once saved: queries and Canonical Fields refer to it.</small>
  {/if}
</div>

<style>
  .sources { display: flex; flex-direction: column; gap: 8px; }
  .source { border: 1px solid var(--border); border-radius: var(--radius); padding: 6px 8px; display: flex; flex-direction: column; gap: 6px; }
  .head { display: flex; align-items: center; gap: 6px; }
  .move { display: flex; flex-direction: column; }
  .move button { padding: 0 4px; font-size: 9px; line-height: 1.2; }
  .name { font-weight: 600; min-width: 80px; }
  .label { flex: 1; min-width: 0; }
  .conds { display: flex; flex-direction: column; gap: 4px; padding-left: 22px; }
  .cond { display: grid; grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr) auto; gap: 4px; align-items: center; }
  .cond input { min-width: 0; padding: 2px 6px; }
  .add-cond { align-self: flex-start; font-size: 11px; padding: 0 6px; }
  .cols { display: flex; flex-direction: column; gap: 3px; padding-left: 22px; }
  .cols > span { font-size: 11px; color: var(--muted); }
  .x { padding: 0 6px; }
  .add { display: flex; gap: 6px; }
  .add input { flex: 1; min-width: 0; }
  .err { color: var(--danger); }
  small, .small { font-size: 11px; }
  p { margin: 0; }
  @media (max-width: 520px) { .cond { grid-template-columns: 1fr auto; } }
</style>
