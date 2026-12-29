<script lang="ts">
  import { viewer } from '../lib/viewer.svelte';
  import type { Model } from '../lib/model';
  import type { Tok } from '../lib/tokens';

  // One line of source. An identifier leads to its definition. `strip` drops the indent, for lines that set their own.
  let { toks, strip = false, M = viewer.M! }: { toks: Tok[]; strip?: boolean; M?: Model } = $props();
  const shown = $derived.by(() => {
    let first = strip;
    return toks.map((k) => { let t = k.t.replace(/\t/g, '  '); if (first) t = t.trimStart(); if (t) first = false; return { ...k, t }; }).filter((k) => k.t);
  });
</script>

{#each shown as k}{#if k.def !== undefined}<button class="{k.c} inline decoration-1 underline-offset-3 hover:underline" title={M.T.defs[k.def].sig} onclick={() => viewer.def(k.def!, M)}>{k.t}</button>{:else}<span class={k.c}>{k.t}</span>{/if}{/each}
