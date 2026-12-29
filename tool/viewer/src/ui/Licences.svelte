<script lang="ts">
  import { X } from '@lucide/svelte';
  import { Dialog } from 'bits-ui';
  import { licences } from '../lib/licences.svelte';
</script>

<Dialog.Root bind:open={licences.open}>
  <Dialog.Portal>
    <Dialog.Overlay class="veil fixed inset-0 z-40 bg-black/25 dark:bg-black/50" />
    <Dialog.Content class="pop fixed top-[max(12px,8vh)] left-1/2 z-50 flex max-h-[84vh] w-[min(46rem,calc(100vw-24px))] -translate-x-1/2 flex-col overflow-hidden rounded-xl border bg-bg shadow-pop outline-none">
      <div class="flex shrink-0 items-center border-b py-2 pr-2 pl-4"><Dialog.Title class="flex-1 font-semibold">Licences</Dialog.Title><Dialog.Close class="grid size-8 place-items-center rounded-md text-mut hover:bg-raised hover:text-ink" aria-label="Close"><X size={16} /></Dialog.Close></div>
      <!-- svelte-ignore a11y_no_noninteractive_tabindex: the keyboard scrolls it -->
      <pre id="licences" tabindex="0" class="min-h-0 flex-1 overflow-auto p-4 font-mono text-xs leading-relaxed whitespace-pre-wrap">{licences.text}</pre>
    </Dialog.Content>
  </Dialog.Portal>
</Dialog.Root>
