<script lang="ts">
  import ArrowLeft from '@lucide/svelte/icons/arrow-left';
  import ExternalLink from '@lucide/svelte/icons/external-link';
  import X from '@lucide/svelte/icons/x';
  import { diff, dull, isError, tidy } from '../lib/values';
  import { viewer } from '../lib/viewer.svelte';
  import Bits from './Bits.svelte';
  import Source from './Source.svelte';
  import Value from './Value.svelte';

  // What the reader opened. With nothing open it follows the current call.
  const M = $derived(viewer.M!), p = $derived(viewer.panel), a = $derived(viewer.act);
  const title = $derived(!p ? M.label(a) : 'hiding' in p ? 'Hide functions' : 'file' in p ? `${p.file.split('/').pop()}:${p.line}` : p.name);

  const now = $derived.by(() => {
    if (p) return null;
    const n = M.T.nodes[a], f = M.fn(a), given = n.in.map((v, j): [string, string] => [f.params[j], v]).filter((x) => !dull(tidy(x[1])));
    const recv = f.name.includes('.') && !f.lit && f.params?.length ? given.filter((x) => x[0] === f.params[0]) : [];
    return { n, recv, args: given.filter((x) => !recv.includes(x)), changed: n.in.flatMap((v, j) => (n.post[j] === undefined ? [] : diff(tidy(v), tidy(n.post[j]), f.params[j]))) };
  });
  const calls = $derived.by(() => {
    if (!p || !('file' in p)) return [];
    const fi = M.T.fns.findIndex((f) => f.file === p.file && f.line === p.line); return fi < 0 ? [] : M.order.filter((i) => M.T.nodes[i].fn === fi);
  });
  const said = (i: number) => (M.args(i, 50) || 'no arguments') + (M.T.nodes[i].panic ? ' → panic' : M.outs(i, 50) ? ' → ' + M.outs(i, 50) : '');

  // A named result has its name, others say what they are when there is more than one.
  const result = (j: number) => { const n = M.T.nodes[a], name = M.fn(a).results[j]; return name && name !== '_' ? name : n.out.length < 2 ? '' : j === n.out.length - 1 && isError(n.out[j]) ? 'Error' : `Result ${j + 1}`; };

  // What was opened takes the focus. Following the current call never does.
  let heading: HTMLElement | undefined = $state();
  $effect(() => { if (p) heading?.focus({ preventScroll: true }); });
  let box: HTMLElement | undefined = $state();
  $effect(() => { if (!p) void a; if (box) box.scrollTop = 0; });
  const button = 'h-8 rounded-md border px-3 text-[13px] font-medium hover:bg-surface';
</script>

{#snippet group(title: string, items: [string, string][], id: string, bad = false)}
  <section class="border-b px-4 py-3.5 last:border-0">
    <h3 class="text-[13px] font-semibold {bad ? 'text-bad' : 'text-mut'}">{title}</h3>
    {#each items as [n, v], j (id + a + ':' + j)}<div class="mt-2"><Value name={n} value={v} id="{id}{j}" /></div>{/each}
  </section>
{/snippet}

<aside aria-label={title} class="flex h-full flex-col bg-bg">
  <header class="flex h-11 shrink-0 items-center gap-1 border-b pr-1.5 pl-4">
    {#if viewer.panels.length > 1}<button class="-ml-2 grid size-8 shrink-0 place-items-center rounded-md text-mut hover:bg-raised hover:text-ink" title="Back" aria-label="Back" onclick={() => viewer.panelBack()}><ArrowLeft size={16} aria-hidden="true" /></button>{/if}
    <h2 bind:this={heading} tabindex="-1" class="min-w-0 outline-none flex-1 truncate text-sm font-semibold {p && ('hiding' in p || 'text' in p) ? '' : 'font-mono text-[13px]'}" title={p && 'file' in p ? `${p.file}:${p.line}` : title}>{title}</h2>
    <button class="grid size-8 shrink-0 place-items-center rounded-md text-mut hover:bg-raised hover:text-ink" title="Close" aria-label="Close" onclick={() => viewer.panelClose()}><X size={16} aria-hidden="true" /></button>
  </header>

  {#if p && 'file' in p}
    {#if p.sig}<p class="max-h-28 shrink-0 overflow-y-auto border-b px-4 py-2.5 font-mono text-[13px] leading-normal wrap-anywhere">{p.sig}</p>{/if}
    {#if calls.length}
      <div class="max-h-48 shrink-0 overflow-y-auto border-b px-2 py-2">
        <div class="px-2 pb-1 text-[13px] text-mut">Called {calls.length === 1 ? 'once' : calls.length + ' times'} in this trace</div>
        {#each calls.slice(0, 20) as i}
          <button class="block w-full rounded-md px-2 py-1 font-mono text-xs leading-normal wrap-anywhere hover:bg-surface" onclick={() => { if (viewer.small) viewer.panels = []; void viewer.go(i); }}><Bits text={said(i)} /></button>
        {/each}
        {#if calls.length > 20}<div class="px-2 pt-1 text-xs text-mut">and {calls.length - 20} more</div>{/if}
      </div>
    {/if}
    <div class="min-h-0 flex-1"><Source file={p.file} line={p.line} /></div>
    <footer class="flex shrink-0 flex-wrap items-center gap-2 border-t px-4 py-2 text-[13px]">
      <label for="editor" class="text-mut">Open in</label>
      <select id="editor" class="h-8 rounded-md border bg-bg px-2" bind:value={viewer.editor} onchange={() => viewer.keepUi()}><option value="hx">Helix</option><option value="code">VS Code</option><option value="goland">GoLand</option></select>
      <button class={button} onclick={() => viewer.copy('command', viewer.command(p))}>{viewer.copied === 'command' ? 'Copied' : 'Copy command'}</button>
    </footer>
  {:else}
    <div bind:this={box} class="min-h-0 flex-1 overflow-y-auto">
      {#if now}
        {const n = $derived(now.n)}
        {#if n.panic}{@render group(`Panicked at line ${n.panic}`, [], 'out', true)}{:else}{@render group(n.out.length ? 'Returned' : 'Returned nothing', n.out.map((v, j) => [result(j), v]), 'out', M.failed(a))}{/if}
        {@render group(now.args.length ? 'Given' : 'Given nothing that was recorded', now.args, 'in')}
        {#if now.changed.length}
          <section class="border-b px-4 py-3.5 last:border-0">
            <h3 class="text-[13px] font-semibold text-mut">Changed by the call</h3>
            {#each now.changed as x}
              <div class="mt-2 font-mono text-[13px] leading-[1.6] wrap-anywhere"><div class="font-semibold">{x.k}</div><del class="text-mut decoration-mut">{x.a}</del> <span class="text-mut" aria-hidden="true">→</span> <ins class="no-underline"><Bits text={x.b} /></ins></div>
            {/each}
          </section>
        {/if}
        {#if now.recv.length}{@render group('Called on', now.recv, 'on')}{/if}
      {:else if p && 'hiding' in p}
        <div class="border-b px-4 py-3.5">
          <p class="leading-normal text-mut">A hidden call leaves a small link on its line. Calls that failed or have a note stay, unless you hide the function yourself. Press h to hide the current one.</p>
          <div class="mt-3 flex flex-wrap gap-2">
            <button class={button} onclick={() => viewer.toggleReveal()}>{viewer.reveal ? 'Hide them again' : 'Show all for now'}</button>
            {#if Object.keys(viewer.hid).length}<button class={button} onclick={() => viewer.resetHidden()}>Undo my changes</button>{/if}
          </div>
        </div>
        <div class="p-2">
          {#each viewer.names as e (e.name)}
            <button aria-pressed={e.off} class="group flex w-full items-baseline gap-3 rounded-md px-2 py-1.5 hover:bg-surface" onclick={() => viewer.hideFn(e.name, !e.off)}>
              <span class="min-w-0 flex-1 font-mono text-[13px] wrap-anywhere {e.off ? 'text-mut' : ''}">{e.name}</span>
              <span class="shrink-0 font-mono text-xs text-mut tabular-nums">{e.n}×</span>
              <span class="w-9 shrink-0 text-right text-[13px] font-medium {e.off ? 'text-accent' : 'text-mut group-hover:text-ink'}">{e.off ? 'Show' : 'Hide'}</span>
            </button>
          {/each}
        </div>
      {:else if p && 'sig' in p}
        <p class="border-b px-4 py-3 font-mono text-[13px] leading-normal wrap-anywhere">{p.sig}</p>
        <p class="px-4 py-3.5 leading-relaxed">This lives outside your module, so it isn't in the trace.{#if p.url.startsWith('https://')}<br><a class="inline-flex items-center gap-1.5 font-medium text-accent hover:underline" href={p.url} target="_blank" rel="noopener noreferrer">Read the docs on pkg.go.dev<ExternalLink size={13} aria-hidden="true" /></a>{/if}</p>
      {:else if p && 'value' in p}
        {#key p}<div class="px-4 py-3.5"><Value value={p.value} id="full" raw /></div>{/key}
      {:else if p && 'text' in p}
        <pre class="px-4 py-3.5 font-mono text-[13px] leading-relaxed whitespace-pre-wrap wrap-anywhere">{p.text}</pre>
      {/if}
    </div>
  {/if}
</aside>
