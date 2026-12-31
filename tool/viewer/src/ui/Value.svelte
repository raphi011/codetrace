<script lang="ts">
  import Check from '@lucide/svelte/icons/check';
  import Copy from '@lucide/svelte/icons/copy';
  import Waypoints from '@lucide/svelte/icons/waypoints';
  import { parse, tidy } from '../lib/values';
  import { value as about } from '../lib/context';
  import { viewer } from '../lib/viewer.svelte';
  import Add from './Add.svelte';
  import ValueTree from './ValueTree.svelte';

  // One recorded value with its name, and a way to copy it as recorded. `raw` shows it with its types, too.
  let { name = '', value, id, raw = false, call = viewer.act, label = name, at }: { /** which value it is, for where it came from */ at?: string; label?: string; call?: number; name?: string; value: string; id: string; raw?: boolean } = $props();
  const tree = $derived(parse(raw ? value : tidy(value)));
</script>

<div class="group relative font-mono text-[13px] leading-[1.6]">
  {#if name}<div class="{at ? 'pr-20' : 'pr-14'} font-semibold wrap-anywhere">{name}</div>{/if}
  <div class={name ? '' : at ? 'pr-20' : 'pr-14'}><ValueTree v={tree} root /></div>
  {#if at}<button class="absolute -top-0.5 right-14 grid size-6 place-items-center rounded bg-bg text-mut opacity-0 group-hover:opacity-100 hover:bg-raised hover:text-ink focus-visible:opacity-100 [@media(hover:none)]:opacity-100" title="Where did this come from?" aria-label="Where {name || 'this value'} came from" onclick={() => viewer.show({ name: label || 'What the call returned', value, call, at })}><Waypoints size={13} aria-hidden="true" /></button>{/if}
  <Add what={() => about(label, value, call)} name={label || 'this value'} class="absolute -top-0.5 right-7 bg-bg opacity-0 group-hover:opacity-100 focus-visible:opacity-100 [@media(hover:none)]:opacity-100" />
  <button class="absolute -top-0.5 right-0 grid size-6 place-items-center rounded bg-bg text-mut opacity-0 group-hover:opacity-100 hover:bg-raised hover:text-ink focus-visible:opacity-100 [@media(hover:none)]:opacity-100" title="Copy this value" aria-label="Copy {name || 'this value'}" onclick={() => viewer.copy(id, value)}>
    {#if viewer.copied === id}<Check size={13} aria-hidden="true" />{:else}<Copy size={13} aria-hidden="true" />{/if}
  </button>
</div>
