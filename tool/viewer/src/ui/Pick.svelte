<script lang="ts">
  import Check from '@lucide/svelte/icons/check';
  import Copy from '@lucide/svelte/icons/copy';
  import MessageSquarePlus from '@lucide/svelte/icons/message-square-plus';
  import { Portal } from 'bits-ui';
  import { chat } from '../lib/chat.svelte';
  import { ranges } from '../lib/context';
  import { viewer } from '../lib/viewer.svelte';

  // What to do with selected lines, right where they are.
  $effect(() => { void viewer.M; void viewer.review?.closed; return () => chat.unpick(); }); // they were lines of another run
  const said = $derived(chat.picked.length ? (new Set(chat.picked.map((x) => x.L)).size === 1 ? 'Line ' : 'Lines ') + ranges(chat.picked.map((x) => x.L)) + ' selected' : '');
  const copy = (e: ClipboardEvent) => {
    if (!chat.picked.length || /INPUT|TEXTAREA/.test(document.activeElement?.tagName || '') || !(getSelection()?.isCollapsed ?? true)) return;
    e.clipboardData?.setData('text/plain', chat.source()); e.preventDefault();
  };
  const button = 'flex h-full items-center gap-2 px-3 hover:bg-raised';
</script>

<svelte:window onpointerdown={(e) => chat.press(e)} onpointermove={(e) => chat.drag(e)} onpointerup={(e) => chat.release(e)} onpointercancel={() => chat.cancel()} />
<svelte:document oncopy={copy} />

<p class="sr-only" aria-live="polite">{said}{said && `. ${chat.on ? 'Press c to ask about them, shift' : 'Shift'} with an arrow for more lines.`}</p>
{#if chat.picked.length && chat.spot}
  <!-- Out of the page, which can't be pressed beside a part that fills the window. -->
  <Portal><div data-pick class="pop fixed z-40 flex h-8 items-center overflow-hidden rounded-lg border bg-bg text-[13px] font-medium shadow-pop" style:left="{Math.max(8, Math.min(innerWidth - (chat.on ? 250 : 100), chat.spot.x + 32))}px" style:top="{Math.max(8, Math.min(innerHeight - 44, chat.spot.y + 8))}px">
    {#if chat.on}<button class="{button} border-r" title={said} onpointerdown={(e) => e.preventDefault()} onclick={() => chat.addPicked()}><MessageSquarePlus size={14} class="text-accent" aria-hidden="true" />Ask about this<kbd class="rounded border bg-surface px-1.5 font-mono text-[11px] leading-4.5 text-mut">c</kbd></button>{/if}
    <button class={button} title={said} onpointerdown={(e) => e.preventDefault()} onclick={() => viewer.copy('lines', chat.source())}>{#if viewer.copied === 'lines'}<Check size={14} aria-hidden="true" />Copied{:else}<Copy size={14} aria-hidden="true" />Copy{/if}</button>
  </div></Portal>
{/if}
