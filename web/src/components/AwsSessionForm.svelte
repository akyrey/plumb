<script lang="ts">
  import { untrack } from 'svelte';
  import { AWS_REGIONS, aliasError, fromForm, sameSettings, toForm, validateForm, type AwsSettingsForm } from '../lib/awsSettings';
  import type { AwsSession, AwsSettings } from '../lib/types';

  interface Props {
    /** The session to edit; undefined creates a new one. */
    session?: AwsSession;
    /** Start URL and SSO region a new session starts from (usually the team's). */
    template?: AwsSettings;
    /** All sessions, to keep aliases unique. */
    sessions: AwsSession[];
    /** True when the edited session is the one in use. */
    active: boolean;
    busy: boolean;
    error: string;
    onsave: (alias: string, settings: AwsSettings, activate: boolean) => void;
    oncancel: () => void;
  }
  let { session, template, sessions, active, busy, error, onsave, oncancel }: Props = $props();

  // The form starts from the session; later prop changes are ignored on purpose.
  const initial = untrack(() => session);
  let alias = $state(initial?.alias ?? '');
  const start = untrack(() => template);
  let form = $state<AwsSettingsForm>(
    initial ? toForm(initial.settings) : { ...toForm(undefined), startUrl: start?.sso.startUrl ?? '', ssoRegion: start?.sso.region ?? '' },
  );
  let touched = $state(false);

  const errors = $derived(validateForm(form));
  const aliasProblem = $derived(aliasError(alias, sessions, initial?.id));
  const valid = $derived(!aliasProblem && Object.keys(errors).length === 0);
  const unchanged = $derived(!!initial && initial.alias === alias.trim() && sameSettings(fromForm(form), initial.settings));
  const logsRegionHint = $derived(form.ssoRegion.trim() || 'the SSO region');

  const fields: { key: keyof AwsSettingsForm; label: string; placeholder: string; list?: boolean; mono?: boolean }[] = [
    { key: 'startUrl', label: 'SSO start URL', placeholder: 'https://my-org.awsapps.com/start' },
    { key: 'ssoRegion', label: 'SSO region', placeholder: 'eu-west-1', list: true },
    { key: 'accountId', label: 'Account ID', placeholder: 'Choose after signing in', mono: true },
    { key: 'roleName', label: 'Role (permission set)', placeholder: 'Choose after signing in' },
    { key: 'logsRegion', label: 'Logs region', placeholder: '', list: true },
  ];

  function submit(activate: boolean) {
    touched = true;
    if (valid) onsave(alias.trim(), fromForm(form), activate);
  }
</script>

<form onsubmit={(e) => { e.preventDefault(); submit(false); }} novalidate data-testid="aws-session-form">
  <div class="grid">
    <label for="aws-alias">Session alias</label>
    <div class="field">
      <input
        id="aws-alias"
        bind:value={alias}
        placeholder="e.g. Staging read-only"
        autocomplete="off"
        aria-invalid={touched && !!aliasProblem}
        aria-describedby={touched && aliasProblem ? 'aws-alias-error' : undefined}
        data-testid="aws-alias"
      />
      {#if touched && aliasProblem}<span class="hint error" id="aws-alias-error">{aliasProblem}</span>{/if}
    </div>
    {#each fields as f (f.key)}
      <label for="aws-{f.key}">{f.label}</label>
      <div class="field">
        <input
          id="aws-{f.key}"
          class:mono={f.mono}
          bind:value={form[f.key]}
          placeholder={f.key === 'logsRegion' ? `Same as ${logsRegionHint}` : f.placeholder}
          list={f.list ? 'aws-regions' : undefined}
          autocomplete="off"
          spellcheck="false"
          aria-invalid={touched && !!errors[f.key]}
          aria-describedby={touched && errors[f.key] ? `aws-${f.key}-error` : undefined}
          data-testid="aws-{f.key}"
        />
        {#if touched && errors[f.key]}<span class="hint error" id="aws-{f.key}-error">{errors[f.key]}</span>{/if}
      </div>
    {/each}
  </div>
  <datalist id="aws-regions">
    {#each AWS_REGIONS as r (r)}<option value={r}></option>{/each}
  </datalist>
  <p class="muted note">
    {#if active}Saving switches plumb to the new values at once.{:else}Kept in your local plumb database.{/if}
    If the start URL is new to plumb, you'll be asked to sign in. Tokens stay in your OS keychain.
    Leave the account and role empty to pick them from a list once you're signed in.
  </p>
  {#if error}<div class="err-box">{error}</div>{/if}
  <div class="buttons">
    <button type="button" onclick={oncancel} disabled={busy}>Cancel</button>
    {#if !active}
      <button type="button" onclick={() => submit(true)} disabled={busy || (touched && !valid)} data-testid="aws-save-use">Save and use</button>
    {/if}
    <button type="submit" class="primary" disabled={busy || unchanged || (touched && !valid)} data-testid="aws-save">
      {busy ? 'Saving…' : initial ? 'Save changes' : 'Create session'}
    </button>
  </div>
</form>

<style>
  form { display: flex; flex-direction: column; gap: 10px; }
  .grid { display: grid; grid-template-columns: max-content 1fr; gap: 8px 12px; align-items: start; }
  .grid label { font-size: 12px; color: var(--muted); text-align: right; padding-top: 6px; }
  .field { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
  .field input { width: 100%; box-sizing: border-box; }
  .field input[aria-invalid='true'] { border-color: var(--danger); }
  .hint { font-size: 11px; }
  .hint.error { color: var(--danger); }
  .note { font-size: 12px; }
  @media (max-width: 480px) {
    .grid { grid-template-columns: 1fr; }
    .grid label { text-align: left; padding-top: 0; }
  }
</style>
