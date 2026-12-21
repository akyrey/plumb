<script lang="ts">
  import type { TeamConfigFile } from '../lib/teamConfig';

  interface Props {
    file: TeamConfigFile;
    busy: boolean;
    /** Shows the file without letting it be changed (a team config from git). */
    readOnly?: boolean;
    onsave: (text: string) => void;
    oncancel: () => void;
  }
  let { file, busy, readOnly = false, onsave, oncancel }: Props = $props();

  // svelte-ignore state_referenced_locally
  let text = $state(file.text);
  const changed = $derived(text !== file.text);

  function onKey(e: KeyboardEvent) {
    if (e.key === 's' && (e.metaKey || e.ctrlKey)) {
      e.preventDefault();
      if (changed && !busy && !readOnly) onsave(text);
    }
  }
</script>

<div class="file">
  {#if !readOnly}
    <p class="muted small">
      Everything else (Canonical Fields, sso) lives here. plumb checks the file like <code>plumb validate</code> before saving.
    </p>
  {/if}
  <textarea class="mono" bind:value={text} onkeydown={onKey} readonly={readOnly} spellcheck="false" aria-label="plumb.yaml" data-testid="cfg-file"
  ></textarea>
  {#if readOnly}
    <div class="buttons"><button type="button" onclick={oncancel}>Close</button></div>
  {:else}
  <div class="buttons">
    <button type="button" class="ghost left" onclick={() => (text = file.text)} disabled={busy || !changed}>Discard changes</button>
    <button type="button" onclick={oncancel} disabled={busy}>Close</button>
    <button type="button" class="primary" onclick={() => onsave(text)} disabled={busy || !changed} data-testid="cfg-file-save"
      >{busy ? 'Saving…' : 'Save'} <span class="kbd">⌘S</span></button
    >
  </div>
  {/if}
</div>

<style>
  .file { display: flex; flex-direction: column; gap: 8px; }
  .small { font-size: 11px; margin: 0; }
  textarea { width: 100%; height: min(60vh, 520px); resize: vertical; line-height: 1.5; tab-size: 2; white-space: pre; }
  .left { margin-right: auto; }
  .kbd { opacity: 0.7; font-size: 11px; margin-left: 4px; }
</style>
