<script lang="ts">
  import { session } from '../lib/session.svelte';
  import { withContext } from '../lib/trail';
  import MultiPicker from './MultiPicker.svelte';

  const items = $derived((session.environment?.apps ?? []).map((a) => ({ name: a.name, label: a.label, detail: a.logGroup })));
</script>

<MultiPicker
  {items}
  selected={session.trail?.ctx.apps ?? []}
  noun="apps"
  onchange={(apps) => session.update((t) => withContext(t, { apps }))}
  testid="apps"
/>
