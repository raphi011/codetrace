<script lang="ts">
  import MessageSquarePlus from '@lucide/svelte/icons/message-square-plus';
  import { chat } from '../lib/chat.svelte';
  import type { Ctx } from '../lib/context';

  // Adds one thing to the question in the chat. Not there in a page without a chat.
  let { what, name, class: more = '' }: { what: () => Ctx | null; name: string; class?: string } = $props();
</script>

{#if chat.on}<button class="grid size-6 shrink-0 place-items-center rounded-md text-mut hover:bg-raised hover:text-ink {more}" title="Ask about {name}" aria-label="Ask about {name}" onclick={() => chat.add(what())}><MessageSquarePlus size={14} aria-hidden="true" /></button>{/if}
