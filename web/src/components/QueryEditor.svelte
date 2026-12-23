<script lang="ts">
  // The Insights query text, with colors, lint and completion (D61).
  import { onMount } from 'svelte';
  import { autocompletion, type CompletionContext as CMContext, type CompletionResult } from '@codemirror/autocomplete';
  import { defaultKeymap, history, historyKeymap } from '@codemirror/commands';
  import { linter } from '@codemirror/lint';
  import { EditorState, Prec, RangeSetBuilder } from '@codemirror/state';
  import { Decoration, EditorView, keymap, ViewPlugin, type DecorationSet, type ViewUpdate } from '@codemirror/view';
  import { completeAt, type CompletionContext } from '../lib/insightsComplete';
  import { lintQuery } from '../lib/insightsLint';
  import { tokenize } from '../lib/insightsSyntax';

  interface Props {
    value: string;
    onrun: () => void;
    /** What completion can offer, read when it opens. */
    context: () => CompletionContext;
  }
  let { value = $bindable(), onrun, context }: Props = $props();

  let host: HTMLDivElement;
  let view = $state.raw<EditorView>();

  function decorate(v: EditorView): DecorationSet {
    const builder = new RangeSetBuilder<Decoration>();
    for (const t of tokenize(v.state.doc.toString())) builder.add(t.from, t.to, Decoration.mark({ class: `tok-${t.type}` }));
    return builder.finish();
  }

  const colors = ViewPlugin.fromClass(
    class {
      decorations: DecorationSet;
      constructor(v: EditorView) {
        this.decorations = decorate(v);
      }
      update(u: ViewUpdate) {
        if (u.docChanged) this.decorations = decorate(u.view);
      }
    },
    { decorations: (p) => p.decorations },
  );

  function complete(c: CMContext): CompletionResult | null {
    const found = completeAt(c.state.doc.toString(), c.pos, context(), c.explicit);
    if (!found) return null;
    return { from: found.from, options: found.options.map(({ kind, ...o }) => ({ ...o, type: kind })) };
  }

  const runKey = Prec.highest(
    keymap.of([
      {
        key: 'Mod-Enter',
        run: () => {
          onrun();
          return true;
        },
      },
    ]),
  );

  const extensions = [
    runKey,
    history(),
    keymap.of([...defaultKeymap, ...historyKeymap]),
    EditorView.lineWrapping,
    EditorView.contentAttributes.of({ 'aria-label': 'Insights query', 'data-testid': 'query-text', spellcheck: 'false' }),
    colors,
    autocompletion({ override: [complete], icons: false }),
    linter((v) => lintQuery(v.state.doc.toString())),
    EditorView.updateListener.of((u) => {
      if (u.docChanged) value = u.state.doc.toString();
    }),
  ];

  const stateFor = (doc: string) => EditorState.create({ doc, extensions });

  onMount(() => {
    const created = new EditorView({ parent: host, state: stateFor(value) });
    view = created;
    return () => created.destroy();
  });

  // Text set from outside (another step, Revert) starts a new undo history,
  // so undo never brings back another query's text.
  $effect(() => {
    if (view && view.state.doc.toString() !== value) view.setState(stateFor(value));
  });
</script>

<div class="query" bind:this={host}></div>

<style>
  .query {
    display: flex; flex-direction: column; flex-shrink: 0; min-height: 66px; max-height: 50vh; resize: vertical; overflow: hidden;
    border: 1px solid var(--border); border-radius: var(--radius); background: var(--panel);
  }
  .query:focus-within { outline: 2px solid var(--accent); outline-offset: -1px; }
  .query :global(.cm-editor) { flex: 1; min-height: 0; outline: none; }
  .query :global(.cm-scroller) { font-family: var(--mono); font-size: 12px; line-height: 1.5; }
  .query :global(.cm-content) { caret-color: var(--text); }
  .query :global(.tok-command) { color: var(--accent); font-weight: 600; }
  .query :global(.tok-keyword) { color: var(--accent); }
  .query :global(.tok-function) { color: var(--violet); }
  .query :global(.tok-variable) { color: var(--src-5); font-weight: 600; }
  .query :global(.tok-string) { color: var(--ok); }
  .query :global(.tok-regex) { color: var(--warn); }
  .query :global(.tok-number) { color: var(--src-3); }
  .query :global(.tok-comment) { color: var(--muted); font-style: italic; }
  .query :global(.tok-pipe), .query :global(.tok-operator) { color: var(--muted); }
  .query :global(.cm-tooltip) { background: var(--panel); color: var(--text); border: 1px solid var(--border); border-radius: var(--radius); }
  .query :global(.cm-tooltip.cm-tooltip-autocomplete > ul) { font-family: var(--mono); font-size: 12px; }
  .query :global(.cm-tooltip.cm-tooltip-autocomplete > ul > li[aria-selected]) { background: var(--accent-soft); color: var(--text); }
  .query :global(.cm-completionMatchedText) { text-decoration: none; font-weight: 700; }
  .query :global(.cm-completionDetail) { color: var(--muted); font-style: normal; }
</style>
