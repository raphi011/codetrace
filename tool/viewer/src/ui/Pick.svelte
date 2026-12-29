<script lang="ts">
  import MessageSquarePlus from '@lucide/svelte/icons/message-square-plus';
  import { Portal } from 'bits-ui';
  import { chat } from '../lib/chat.svelte';
  import { ranges } from '../lib/context';
  import { viewer } from '../lib/viewer.svelte';

  // What to do with selected lines, right where they are.
  $effect(() => { void viewer.M; void viewer.review?.closed; return () => { chat.picked = []; chat.spot = null; }; }); // they were lines of another run
  let timer: ReturnType<typeof setTimeout>;
  const said = $derived(chat.picked.length ? (new Set(chat.picked.map((x) => x.L)).size === 1 ? 'Line ' : 'Lines ') + ranges(chat.picked.map((x) => x.L)) + ' selected' : '');
</script>

<svelte:window onpointerdown={(e) => chat.press(e)} onpointerup={(e) => chat.release(e)} />
<svelte:document onselectionchange={() => { clearTimeout(timer); timer = setTimeout(() => chat.fromBrowser(), 350); }} />

<p class="sr-only" aria-live="polite">{said}{said && '. Press c to ask about them, shift with an arrow for more lines.'}</p>
{#if chat.picked.length && chat.spot}
  <!-- Out of the page, which can't be pressed beside a part that fills the window. -->
  <Portal><button data-pick class="pop fixed z-40 flex h-8 items-center gap-2 rounded-lg border bg-bg px-3 text-[13px] font-medium shadow-pop hover:bg-raised" style:left="{Math.max(8, Math.min(innerWidth - 170, chat.spot.x + 6))}px" style:top="{Math.max(8, Math.min(innerHeight - 44, chat.spot.y + 8))}px"
    title={said} onpointerdown={(e) => e.preventDefault()} onclick={() => chat.addPicked()}><MessageSquarePlus size={14} class="text-accent" aria-hidden="true" />Ask about this<kbd class="rounded border bg-surface px-1.5 font-mono text-[11px] leading-4.5 text-mut">c</kbd></button></Portal>
{/if}
