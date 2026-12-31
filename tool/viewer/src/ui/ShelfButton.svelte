<script lang="ts">
  import Library from '@lucide/svelte/icons/library';
  import { chat } from '../lib/chat.svelte';
  import { shelf } from '../lib/shelf.svelte';

  // The way to the list of recordings. A link, so that it can also open in another tab, where this page and its chat stay.
  const title = $derived('All projects and recordings' + (chat.said.length ? '. This ends the chat, unless you open it in a new tab' : ''));
</script>

{#if shelf.on}<a class="grid size-8 shrink-0 place-items-center rounded-md text-mut hover:bg-raised hover:text-ink" href={shelf.home} {title} aria-label={title}><Library size={16} aria-hidden="true" /></a>{/if}
