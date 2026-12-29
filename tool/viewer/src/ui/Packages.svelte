<script lang="ts">
  import { Eye, EyeOff, Layers } from '@lucide/svelte';
  import { Popover } from 'bits-ui';
  import { pkg as about } from '../lib/context';
  import { viewer } from '../lib/viewer.svelte';

  import Add from './Add.svelte';

  // The packages of the run, busiest first. Pointing at one lights up its calls, and a click folds them.
  let { compact = false }: { compact?: boolean } = $props();
  const M = $derived(viewer.M!);
  // Only what is shown counts. The timeline has the main call alone, without the setup.
  const seen = $derived.by(() => { const c = new Map<string, number>(); viewer.line.forEach((i) => c.set(M.pkg(i), (c.get(M.pkg(i)) || 0) + 1)); return c; });
  const drawn = $derived(new Set(viewer.layout.bars.map((b) => M.pkg(b.i))));
  const list = $derived((viewer.setup ? M.allPkgs : M.pkgs).map((p) => ({ pkg: p.pkg, all: p.n, n: seen.get(p.pkg) || 0 })).sort((a, b) => b.n - a.n || b.all - a.all));
  const light = (pkg: string) => (viewer.lit = drawn.has(pkg) ? pkg : null);
  const folded = $derived(list.filter((p) => viewer.folded[p.pkg]).length);
  const tinted = $derived(M.pkgs.filter((p) => M.hue(p.pkg) !== 'var(--p-other)'));
  const most = $derived(list[0]?.n || 1);
</script>

<Popover.Root onOpenChange={(on) => { if (!on) viewer.lit = null; }}>
  <Popover.Trigger class="flex h-8 shrink-0 items-center gap-2 rounded-md px-2 font-medium text-mut hover:bg-raised hover:text-ink data-[state=open]:bg-raised data-[state=open]:text-ink" title="Packages">
    {#if compact || viewer.w < 1100}<Layers size={16} /><span class="sr-only">Packages</span>{:else}<span class="flex -space-x-0.5" aria-hidden="true">{#each tinted as p (p.pkg)}<span class="size-2.5 rounded-full ring-2 ring-bg" style:background={M.hue(p.pkg)}></span>{/each}</span>Packages{/if}
    {#if folded}<span class="rounded bg-accent/12 px-1.5 text-xs text-accent">{folded} folded</span>{/if}
  </Popover.Trigger>
  <Popover.Portal>
    <Popover.Content align="end" sideOffset={6} collisionPadding={8} class="pop z-50 flex max-h-[min(70vh,34rem)] w-80 max-w-[calc(100vw-16px)] flex-col overflow-hidden rounded-xl border bg-bg shadow-pop">
      <p class="border-b px-3.5 py-2.5 text-xs leading-relaxed text-mut">Point at a package to light it up in the timeline. Click to fold its calls. The busiest have a colour.</p>
      <ul class="min-h-0 overflow-y-auto p-1.5" onpointerleave={() => (viewer.lit = null)}>
        {#each list as p (p.pkg)}
          {const off = $derived(!!viewer.folded[p.pkg])}
          <li class="group/pkg flex items-center gap-1">
            <button
              class="group relative flex h-8 min-w-0 flex-1 items-center gap-2.5 rounded-md px-2 hover:bg-raised {off || !p.n ? 'text-mut' : ''}" aria-pressed={!off} title="{off ? 'Unfold' : 'Fold'} this package: {p.pkg}"
              onpointerenter={() => light(p.pkg)} onfocus={(e) => e.currentTarget.matches(':focus-visible') && light(p.pkg)} onblur={() => (viewer.lit = null)} onclick={() => viewer.foldPkg(p.pkg)}
            >
              <span class="size-2.5 shrink-0 rounded-full" style:background={off ? 'transparent' : M.hue(p.pkg)} style:box-shadow="inset 0 0 0 2px {M.hue(p.pkg)}"></span>
              <span class="min-w-0 flex-1 truncate font-mono text-[13px]">{M.last(p.pkg)}</span>
              {#if p.n}
                <span class="h-1 w-14 shrink-0 overflow-hidden rounded-full bg-ink/8" aria-hidden="true"><span class="block h-full rounded-full" style:width="{Math.max(4, (p.n / most) * 100)}%" style:background={M.hue(p.pkg)}></span></span>
                <span class="w-9 shrink-0 text-right text-xs text-mut tabular-nums">{p.n}<span class="sr-only"> calls</span></span>
              {:else}<span class="shrink-0 text-xs text-mut">{p.all === 1 ? '1 call, hidden' : `${p.all} calls, all hidden`}</span>{/if}
              <span class="shrink-0 text-mut {off ? '' : 'opacity-0 group-hover:opacity-100 group-focus-visible:opacity-100'}">{#if off}<EyeOff size={14} />{:else}<Eye size={14} />{/if}</span>
            </button>
            <Add what={() => about(p.pkg)} name={M.last(p.pkg)} class="opacity-0 group-hover/pkg:opacity-100 focus-visible:opacity-100 pointer-coarse:opacity-100" />
          </li>
        {/each}
      </ul>
    </Popover.Content>
  </Popover.Portal>
</Popover.Root>
