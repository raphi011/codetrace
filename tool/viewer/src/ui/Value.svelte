<script lang="ts">
  import Check from '@lucide/svelte/icons/check';
  import Copy from '@lucide/svelte/icons/copy';
  import { parse, tidy } from '../lib/values';
  import { viewer } from '../lib/viewer.svelte';
  import ValueTree from './ValueTree.svelte';

  // One recorded value with its name, and a way to copy it as recorded. `raw` shows it with its types, too.
  let { name = '', value, id, raw = false }: { name?: string; value: string; id: string; raw?: boolean } = $props();
  const tree = $derived(parse(raw ? value : tidy(value)));
</script>

<div class="group relative font-mono text-[13px] leading-[1.6]">
  {#if name}<div class="pr-8 font-semibold wrap-anywhere">{name}</div>{/if}
  <div class={name ? '' : 'pr-7'}><ValueTree v={tree} root /></div>
  <button class="absolute -top-0.5 right-0 grid size-6 place-items-center rounded bg-bg text-mut opacity-0 group-hover:opacity-100 hover:bg-raised hover:text-ink focus-visible:opacity-100 [@media(hover:none)]:opacity-100" title="Copy this value" aria-label="Copy {name || 'this value'}" onclick={() => viewer.copy(id, value)}>
    {#if viewer.copied === id}<Check size={13} aria-hidden="true" />{:else}<Copy size={13} aria-hidden="true" />{/if}
  </button>
</div>
