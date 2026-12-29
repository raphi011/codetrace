<script lang="ts">
  import MessageSquare from '@lucide/svelte/icons/message-square';
  import MessageSquareOff from '@lucide/svelte/icons/message-square-off';
  import { Popover } from 'bits-ui';
  import { chat } from '../lib/chat.svelte';
  import { shelf } from '../lib/shelf.svelte';

  // Opens and closes the chat. Not there in a page without one, unless a server has a reason for it, which it tells.
</script>

{#if chat.on}<button class="grid size-8 shrink-0 place-items-center rounded-md hover:bg-raised hover:text-ink {chat.open ? 'bg-raised text-ink' : 'text-mut'}" title="Chat with an agent" aria-label="Chat with an agent" aria-pressed={chat.open} onclick={() => (chat.open ? chat.hide() : chat.show())}><MessageSquare size={16} aria-hidden="true" /></button>
{:else if shelf.why}<Popover.Root>
  <Popover.Trigger class="grid size-8 shrink-0 place-items-center rounded-md text-mut hover:bg-raised hover:text-ink data-[state=open]:bg-raised" title="Why there is no chat here" aria-label="Why there is no chat here"><MessageSquareOff size={16} aria-hidden="true" /></Popover.Trigger>
  <Popover.Portal><Popover.Content align="end" sideOffset={6} collisionPadding={8} class="pop z-50 w-80 max-w-[calc(100vw-16px)] rounded-xl border bg-bg p-3.5 text-[13px] leading-relaxed shadow-pop outline-none"><p class="font-semibold">To read only, without chat and editors</p><p class="mt-1 text-mut wrap-anywhere">{shelf.why}</p></Popover.Content></Popover.Portal>
</Popover.Root>{/if}
