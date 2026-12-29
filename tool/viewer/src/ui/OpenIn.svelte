<script lang="ts">
  import Check from '@lucide/svelte/icons/check';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import SquareArrowOutUpRight from '@lucide/svelte/icons/square-arrow-out-up-right';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import { DropdownMenu } from 'bits-ui';
  import { column, command, editors, link, type Editor } from '../lib/editors.svelte';
  import type { Model } from '../lib/model';
  import { viewer, type Panel } from '../lib/viewer.svelte';

  // Opens a line in an editor: the last used one, or another from the list. `of` is what the side panel shows of it.
  let { file, line, M = viewer.M!, of, short = false }: { file: string; line: number; M?: Model; of?: Panel; short?: boolean } = $props();
  const id = $props.id(), is = $derived(editors.pick(viewer.editor)), name = $derived(file.split('/').pop());
  // A finding also shows files that the repository doesn't have, or not like this: from its proof, or its fix.
  const own = $derived(viewer.review?.foreign(file, M)), there = $derived(viewer.review?.inRepository(file, line, M) ?? { M, line, exact: true });
  const at = $derived({ file, line: there.line, col: column(there.M, file, there.line, there.M === M ? of : undefined) }), gone = $derived(editors.state(there.M, file) === 'gone'), disk = $derived(editors.state(there.M, file) || (there.exact ? '' : 'fixed'));
  const why = $derived(gone ? (own === 'added' ? `${name} was added for the proof. The repository doesn't have it.` : own ? `${name} is a new file of the proposed fix. The repository doesn't have it.` : `${name} wasn't in ${M.T.root} when this page was made.`)
    : disk === 'fixed' ? `The proposed fix puts this line in. Without it, line ${at.line} is there.` : `${name} isn't what was recorded, so line ${at.line} may be another one there.`);
  const done = $derived(viewer.copied === id), does = (e: Editor) => (editors.opens(e) ? `Open in ${e.name}` : `Copy the command for ${e.name}`);
  let open = $state(false), failed = $state('');

  async function go(e: Editor, anyway = false) {
    viewer.editor = e.id; viewer.keepUi(); failed = '';
    if (editors.start) { failed = await editors.start(e.id, at, there.M, anyway); if (failed) open = true; }
    else if (e.url) { const a = document.createElement('a'); a.href = link(e, there.M, at); a.click(); }
    else void viewer.copy(id, command(e, there.M, at));
  }
  // What was recorded may be somewhere else in the file by now, so that is said first.
  const main = () => { if (is && !disk) void go(is); else open = true; };
  const part = 'flex h-7 items-center text-[13px] font-medium text-mut hover:bg-raised hover:text-ink', item = 'flex min-h-8 cursor-pointer items-center gap-3 rounded-md px-2.5 py-1 data-highlighted:bg-raised data-disabled:cursor-default data-disabled:opacity-50';
</script>

<div class="flex shrink-0" role="group" aria-label="Open in an editor">
  {#if is}<button class="{part} gap-1.5 rounded-l-md pr-1 pl-2" title="{does(is)}, {name} at line {at.line}{disk ? '. The file is not as it was recorded' : ''}" aria-label="{does(is)}, {name} at line {at.line}" onclick={main}>
    {#if done}<Check size={14} class="text-accent" aria-hidden="true" />{:else if disk}<TriangleAlert size={14} class="text-warn" aria-hidden="true" />{:else}<SquareArrowOutUpRight size={14} aria-hidden="true" />{/if}{#if !short}<span aria-live="polite">{done ? 'Copied' : is.name}</span>{/if}
  </button>{/if}
  <DropdownMenu.Root bind:open onOpenChange={(on) => { if (!on) failed = ''; }}>
    <DropdownMenu.Trigger class="{part} {is ? 'rounded-r-md px-0.5' : 'gap-1 rounded-md px-2'} data-[state=open]:bg-raised data-[state=open]:text-ink" title="Choose an editor" aria-label="Choose an editor for {name} at line {at.line}">{#if !is}{done ? 'Copied' : 'Open'}{/if}<ChevronDown size={14} aria-hidden="true" /></DropdownMenu.Trigger>
    <DropdownMenu.Portal>
      <DropdownMenu.Content align="end" sideOffset={4} collisionPadding={8} class="pop z-50 max-h-[70vh] w-72 max-w-[calc(100vw-16px)] overflow-y-auto rounded-xl border bg-bg p-1.5 text-[13px] shadow-pop outline-none">
        {#if failed || disk}<p role="status" class="mb-1.5 flex gap-2 border-b px-2.5 pt-1 pb-2.5 leading-normal"><TriangleAlert size={14} class="mt-0.5 shrink-0 text-warn" aria-hidden="true" /><span class="min-w-0 wrap-anywhere">{failed || why}</span></p>{/if}
        {#each editors.list as e (e.id)}
          <DropdownMenu.Item class={item} disabled={gone} onSelect={() => go(e, !!(failed || disk))}><span class="min-w-0 flex-1 {e.id === is?.id ? 'font-semibold' : ''}">{e.name}</span>{#if !editors.opens(e)}<span class="text-xs text-mut">copies the command</span>{/if}</DropdownMenu.Item>
        {/each}
        {#if editors.list.length}<DropdownMenu.Separator class="my-1.5 border-t" />{/if}
        <DropdownMenu.Item class={item} onSelect={() => viewer.copy(id, `${file}:${at.line}`)}><span class="min-w-0 flex-1">Copy path and line</span><span class="min-w-0 truncate font-mono text-xs text-mut">{name}:{at.line}</span></DropdownMenu.Item>
      </DropdownMenu.Content>
    </DropdownMenu.Portal>
  </DropdownMenu.Root>
</div>
