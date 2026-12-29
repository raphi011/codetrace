<script lang="ts">
  import Maximize2 from '@lucide/svelte/icons/maximize-2';
  import Minimize2 from '@lucide/svelte/icons/minimize-2';
  import { enlarge } from '../lib/enlarge.svelte';

  // Lets the part of the page around it fill the window, and puts it back. Darker where the key z would do it.
  let { class: more = '' }: { class?: string } = $props();
  let me: HTMLElement | undefined = $state();
  // Asked anew each time: the part itself is only known after what is in it.
  const mine = (el: HTMLElement | null) => !!el && me?.closest('[data-pane]') === el;
  const on = $derived(mine(enlarge.el));
</script>

<button bind:this={me} class="grid size-7 shrink-0 place-items-center rounded-md hover:bg-raised hover:text-ink {mine(enlarge.aim) ? 'text-ink' : 'text-mut'} {more}" title={on ? 'Back to its place (Escape)' : 'Fill the window (z)'} aria-label={on ? 'Back to its place' : 'Fill the window'} onclick={() => enlarge.toggle(me!.closest<HTMLElement>('[data-pane]')!)}>
  {#if on}<Minimize2 size={14} aria-hidden="true" />{:else}<Maximize2 size={14} aria-hidden="true" />{/if}
</button>
