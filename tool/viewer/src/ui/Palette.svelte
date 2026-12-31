<script lang="ts">
  import { ArrowRight, BookOpen, Library, Map as MapIcon, Scale, ClipboardCopy, Code, CornerDownLeft, Eye, EyeOff, ListTree, MessageSquarePlus, MessageSquareText, Maximize2, Moon, Search, SquareStack, Sun, TriangleAlert, Undo2, Workflow } from '@lucide/svelte';
  import { Command, Dialog } from 'bits-ui';
  import { tick, untrack } from 'svelte';
  import { chat } from '../lib/chat.svelte';
  import { enlarge } from '../lib/enlarge.svelte';
  import { nav } from '../lib/history.svelte';
  import { licences } from '../lib/licences.svelte';
  import { holds, kind, matching, shelf } from '../lib/shelf.svelte';
  import { tidy } from '../lib/values';
  import { viewer } from '../lib/viewer.svelte';

  // Find a call, a value or a note, or do something. Opened with Ctrl K, ⌘ K or /.
  const MOST = 50;
  const M = $derived(viewer.M!);
  let text = $state('');
  $effect.pre(() => { if (viewer.palette) text = viewer.q; });
  const q = $derived(text.trim()), low = $derived(q.toLowerCase());

  interface Action { name: string; key?: string; icon: typeof Eye; run: () => unknown; if?: boolean }
  const actions = $derived.by<Action[]>(() => {
    if (!viewer.palette) return []; const act = viewer.act, read = viewer.view === 'read', story = M.notes.story.length > 0;
    return ([
      { name: 'Go to the story', icon: BookOpen, run: () => viewer.toStory(), if: story && viewer.view !== 'story' },
      { name: 'Read the code', icon: Code, run: () => viewer.toRead(), if: !read },
      { name: 'Show the call tree', icon: ListTree, run: () => viewer.toCalls(), if: viewer.view !== 'calls' },
      { name: 'Back to where I was', key: 'b', icon: Undo2, run: () => nav.back(), if: nav.at > 0 },
      { name: enlarge.el ? 'Put the enlarged part back' : 'Let this part fill the window', key: 'z', icon: Maximize2, run: () => void tick().then(() => setTimeout(() => enlarge.toggle(part ?? undefined))), if: !!(enlarge.el || part) },
      { name: `Hide ${M.full(act)}`, key: 'h', icon: EyeOff, run: () => viewer.hideCall(act), if: read && act !== M.main && !viewer.off(act) },
      { name: 'Choose which functions to hide', icon: EyeOff, run: () => viewer.showHidden() },
      { name: viewer.reveal ? 'Hide the hidden calls again' : 'Show all hidden calls for now', icon: Eye, run: () => viewer.toggleReveal(), if: viewer.offs > 0 || viewer.reveal },
      { name: viewer.valsOn ? 'Hide the values panel' : 'Show the values panel', key: 'v', icon: SquareStack, run: () => viewer.flipVals(), if: read },
      { name: viewer.notes ? 'Hide explanations' : 'Show explanations', icon: MessageSquareText, run: () => viewer.toggleNotes() },
      { name: viewer.skip ? "Hide code that didn't run" : "Show code that didn't run", icon: Code, run: () => viewer.toggleSkip() },
      { name: viewer.setup ? 'Hide setup calls' : 'Show setup calls', icon: Workflow, run: () => viewer.toggleSetup(), if: M.roots.length > 1 },
      { name: viewer.view === 'story' ? 'Copy this step as prompt' : 'Copy this call as prompt', icon: ClipboardCopy, run: () => viewer.ask() },
      { name: `Ask about ${chat.here()?.name}`, key: 'c', icon: MessageSquarePlus, run: () => talk(() => chat.addHere()), if: chat.on && !!chat.here() },
      { name: chat.open ? 'Close the chat' : 'Open the chat', icon: MessageSquareText, run: () => talk(() => (chat.open ? chat.hide() : chat.show())), if: chat.on },
      { name: `Map of ${shelf.map?.name}`, icon: MapIcon, run: () => location.assign(shelf.map!.href), if: !!shelf.map },
      { name: 'All projects and recordings', icon: Library, run: () => location.assign(shelf.home), if: shelf.on },
      { name: viewer.dark ? 'Use the light theme' : 'Use the dark theme', icon: viewer.dark ? Sun : Moon, run: () => { viewer.theme = viewer.dark ? 'light' : 'dark'; viewer.keepUi(); } },
      { name: 'Licences', icon: Scale, run: () => licences.show() },
    ] as Action[]).filter((a) => a.if !== false && a.name.toLowerCase().includes(low));
  });
  // What the page shows comes before hidden calls, and those before the setup.
  const hits = $derived.by(() => { if (!viewer.palette || !low) return []; const rank = (i: number) => (M.setup[i] ? 2 : viewer.gone[i] ? 1 : 0); return viewer.find(low).sort((a, b) => rank(a) - rank(b)); });
  // Next and previous match stay out of the setup, unless it's shown or was chosen.
  const near = $derived(viewer.setup ? hits : hits.filter((i) => !M.setup[i])), beyond = $derived(hits.length - near.length);
  const found = $derived(!near.length ? `Calls, ${beyond} in the setup` : `Calls, ${near.length}` + (beyond ? ` and ${beyond} more in the setup` : ''));
  $effect(() => { if (viewer.palette) void shelf.look(); });
  const others = $derived(viewer.palette ? matching(shelf.others, low).slice(0, low ? 12 : 5) : []);
  const notes = $derived(viewer.palette ? M.notes.list.map((n) => ({ n, t: viewer.words(n) })).filter((x) => (low ? x.t.toLowerCase().includes(low) : x.n.kind === 'risk')).slice(0, 12) : []);

  // The lines that ran in the calls that are shown, each with its first call. The page holds only the rows near the screen, so the browser's own search can't find them.
  const LINES = 20, long = $derived(viewer.palette && low.length >= 3);
  const source = $derived.by(() => {
    if (!long) return []; const seen = new Set<string>(), out: { i: number; L: number; t: string; low: string }[] = [];
    for (const i of viewer.line) {
      const n = M.T.nodes[i], f = M.fn(i), raw = M.raw(f.file);
      for (let L = f.line; L <= f.end; L++) { const k = f.file + ':' + L; if (seen.has(k) || M.status(i, L, n.from, n.to + 1) !== 'yes') continue; seen.add(k); const t = (raw[L - 1] || '').trim().replaceAll('\t', '  '); if (t) out.push({ i, L, t, low: t.toLowerCase() }); }
    }
    return out;
  });
  const lines = $derived(long ? source.filter((x) => x.low.includes(low)) : []);
  const around = (s: string, max: number): [string, string, string] | null => { const k = s.toLowerCase().indexOf(low); if (k < 0) return null; const a = k > max ? k - max : 0, z = k + low.length; return [(a ? '…' : '') + s.slice(a, k), s.slice(k, z), s.slice(z, z + 90)]; };

  /** Where the text was found in a call: its name, or a piece of a value around it. */
  function match(i: number): { name: [string, string, string]; label: string; bit: [string, string, string] | null } {
    const name = M.label(i), inName = around(name, 999); if (inName) return { name: inName, label: '', bit: null };
    const n = M.T.nodes[i], none: [string, string, string] = [name, '', ''];
    const given = around(M.args(i, 9999), 24); if (given) return { name: none, label: 'given', bit: given };
    const out = around(M.outs(i, 9999), 24); if (out) return { name: none, label: 'returned', bit: out };
    const thrown = n.threw && around(tidy(n.threw), 24); if (thrown) return { name: none, label: M.T.lang.panicked, bit: thrown };
    for (const v of n.vals) for (let j = 0; j < v.v.length; j++) { const b = around(v.v[j], 24); if (b) return { name: none, label: `${v.n[j]}, line ${v.line}`, bit: b }; }
    return { name: none, label: '', bit: null };
  }
  // Where the focus goes afterwards: into the text after a jump, into a panel that was opened, else back to where it was.
  let part = $state.raw<HTMLElement | null>(null);
  $effect.pre(() => { if (viewer.palette) part = untrack(() => enlarge.el ?? enlarge.aim); });
  let input = $state<HTMLElement | null>(null), from: HTMLElement | null = null, jumped = false, panels = 0;
  const run = (f: () => unknown, jump = false) => { jumped = jump; f(); viewer.palette = false; };
  let talked = false; const talk = (f: () => unknown) => { talked = true; f(); };
  function opened() { talked = false; from = document.activeElement as HTMLElement | null; jumped = false; panels = viewer.panels.length; void tick().then(() => (input as HTMLInputElement | null)?.select()); }
  function closed(e: Event) {
    e.preventDefault(); const back = from?.isConnected && from !== document.body ? from : null; from = null;
    if (licences.open) return document.getElementById('licences')?.focus();
    if (!jumped && viewer.panels.length > panels) return document.querySelector<HTMLElement>('aside h2[tabindex]')?.focus({ preventScroll: true });
    if (chat.input && talked) return chat.input.focus({ preventScroll: true });
    if (!jumped && back) return back.focus({ preventScroll: true });
    void tick().then(() => viewer.reader?.focus?.());
  }
  const keys: [string, string][] = [['j k', 'next, previous call'], ['b', 'back'], ['h', 'hide function'], ['v', 'values'], ['z', 'fill the window'], ['n N', 'next, previous match'], ['← →', 'story steps'], ['/', 'find'], ...(chat.on ? ([['c', 'ask'], ['s', 'select lines']] as [string, string][]) : [])];
  const item = 'flex min-h-9 cursor-pointer items-center gap-3 rounded-md px-2.5 py-1.5 data-selected:bg-raised';
  const heading = 'px-2.5 pt-2.5 pb-1 text-xs font-medium text-mut';
</script>

{#snippet lit(p: [string, string, string])}{p[0]}{#if p[1]}<mark class="rounded-xs bg-accent/20 text-inherit">{p[1]}</mark>{/if}{p[2]}{/snippet}

<Dialog.Root bind:open={viewer.palette}>
  <Dialog.Portal>
    <Dialog.Overlay class="veil fixed inset-0 z-40 bg-black/25 dark:bg-black/50" />
    <Dialog.Content class="pop fixed top-[max(12px,11vh)] left-1/2 z-50 flex max-h-[min(76vh,40rem)] w-[min(44rem,calc(100vw-24px))] -translate-x-1/2 flex-col overflow-hidden rounded-xl border bg-bg shadow-pop outline-none" onOpenAutoFocus={opened} onCloseAutoFocus={closed}>
      <Dialog.Title class="sr-only">Find a call or value</Dialog.Title>
      <Command.Root shouldFilter={false} loop label="Find a call or value" class="flex min-h-0 flex-1 flex-col">
        <div class="flex shrink-0 items-center gap-3 border-b px-4"><Search size={17} class="shrink-0 text-mut" /><Command.Input bind:ref={input} bind:value={text} placeholder="Find a call, value, line of code, note or action" class="h-13 min-w-0 flex-1 bg-transparent text-base outline-none placeholder:text-mut" /><kbd class="rounded border bg-surface px-1.5 text-[11px] leading-5 text-mut">Esc</kbd></div>
        <Command.List class="min-h-0 flex-1 overflow-y-auto p-1.5">
          <Command.Viewport>
            {#if low && !hits.length && !lines.length && !notes.length && !actions.length && !others.length}<p class="px-3 py-10 text-center text-mut">Nothing in this trace holds “{q}”.</p>{/if}
            {#if hits.length}
              <Command.Group value="calls">
                <Command.GroupHeading class={heading}>{found}{hits.length > MOST ? `. The first ${MOST} are listed` : ''}</Command.GroupHeading>
                <Command.GroupItems>
                  {#each hits.slice(0, MOST) as i (i)}
                    {const m = $derived(match(i))}
                    <Command.Item value="call {i}" class={item} onSelect={() => run(() => viewer.pick(q, M.setup[i] ? hits : near, i), true)}>
                      <span class="size-2 shrink-0 rounded-full" style:background={M.hueOf(i)}></span>
                      <span class="max-w-[60%] shrink-0 truncate font-mono text-[13px] font-medium {M.failed(i) ? 'text-bad' : ''}">{@render lit(m.name)}</span>
                      <span class="min-w-0 flex-1 truncate font-mono text-xs text-mut">{#if m.bit}<span class="mr-1.5 font-sans">{m.label}</span><span class="text-ink">{@render lit(m.bit)}</span>{:else}{M.args(i, 50)}{/if}</span>
                      {#if M.setup[i] || viewer.gone[i]}<span class="shrink-0 text-xs text-mut">{M.setup[i] ? 'setup' : 'hidden'}</span>{/if}
                    </Command.Item>
                  {/each}
                </Command.GroupItems>
              </Command.Group>
            {/if}
            {#if lines.length}
              <Command.Group value="code">
                <Command.GroupHeading class={heading}>{lines.length === 1 ? 'Code, 1 line' : `Code, ${lines.length} lines`}{lines.length > LINES ? `. The first ${LINES} are listed` : ''}</Command.GroupHeading>
                <Command.GroupItems>
                  {#each lines.slice(0, LINES) as x (x.i + ':' + x.L)}
                    <Command.Item value="line {x.i}:{x.L}" class={item} onSelect={() => run(() => viewer.go(x.i, x.L), true)}>
                      <Code size={15} class="shrink-0 text-mut" />
                      <span class="min-w-0 flex-1 truncate font-mono text-[13px]">{@render lit(around(x.t, 40)!)}</span>
                      <span class="max-w-[40%] shrink-0 truncate font-mono text-xs text-mut">{M.label(x.i)}:{x.L}</span>
                    </Command.Item>
                  {/each}
                </Command.GroupItems>
              </Command.Group>
            {/if}
            {#if actions.length}
              <Command.Group value="actions">
                <Command.GroupHeading class={heading}>Actions</Command.GroupHeading>
                <Command.GroupItems>
                  {#each actions as a (a.name)}
                    <Command.Item value="do {a.name}" class={item} onSelect={() => run(a.run)}><a.icon size={15} class="shrink-0 text-mut" /><span class="min-w-0 flex-1 truncate">{a.name}</span>{#if a.key}<kbd class="rounded border bg-surface px-1.5 font-mono text-[11px] leading-4.5 text-mut">{a.key}</kbd>{/if}</Command.Item>
                  {/each}
                </Command.GroupItems>
              </Command.Group>
            {/if}
            {#if others.length}
              <Command.Group value="others">
                <Command.GroupHeading class={heading}>Other recordings</Command.GroupHeading>
                <Command.GroupItems>
                  {#each others as c (c.id)}
                    <Command.Item value="open {c.id}" class={item} onSelect={() => run(() => location.assign(shelf.href(c)))}><Library size={15} class="shrink-0 text-mut" /><span class="min-w-0 flex-1 truncate">{c.title}</span><span class="max-w-[50%] shrink-0 truncate text-xs text-mut">{kind(c)}, {holds(c)}</span></Command.Item>
                  {/each}
                </Command.GroupItems>
              </Command.Group>
            {/if}
            {#if notes.length}
              <Command.Group value="notes">
                <Command.GroupHeading class={heading}>{low ? 'Notes' : 'Possible problems'}</Command.GroupHeading>
                <Command.GroupItems>
                  {#each notes as x, k (k)}
                    <Command.Item value="note {k}" class="{item} items-start!" onSelect={() => run(() => viewer.go(x.n.call, x.n.line), true)}>
                      {#if x.n.kind === 'risk'}<TriangleAlert size={15} class="mt-0.5 shrink-0 text-warn" />{:else}<MessageSquareText size={15} class="mt-0.5 shrink-0 text-mut" />{/if}
                      <span class="min-w-0 flex-1"><span class="line-clamp-2 leading-snug">{x.t}</span><span class="block truncate font-mono text-xs text-mut">{M.label(x.n.call)}</span></span><ArrowRight size={14} class="mt-0.5 shrink-0 text-mut" />
                    </Command.Item>
                  {/each}
                </Command.GroupItems>
              </Command.Group>
            {/if}
          </Command.Viewport>
        </Command.List>
      </Command.Root>
      <footer class="flex shrink-0 flex-wrap items-center gap-x-4 gap-y-1 border-t bg-surface px-4 py-2 text-xs text-mut">
        <span class="flex items-center gap-1.5"><kbd class="grid h-4.5 place-items-center rounded border bg-bg px-1"><CornerDownLeft size={10} /></kbd>open</span>
        {#each keys as [k, what]}<span class="flex items-center gap-1.5 max-sm:hidden"><span class="flex gap-0.5">{#each k.split(' ') as c}<kbd class="min-w-4.5 rounded border bg-bg px-1 text-center font-mono text-[11px] leading-4">{c}</kbd>{/each}</span>{what}</span>{/each}
      </footer>
    </Dialog.Content>
  </Dialog.Portal>
</Dialog.Root>

<style>
  :global(.pop) { animation: pop 0.14s ease-out; }
  :global(.veil) { animation: veil 0.14s ease-out; }
  @keyframes -global-pop { from { opacity: 0; scale: 0.98; } }
  @keyframes -global-veil { from { opacity: 0; } }
  @media (prefers-reduced-motion: reduce) { :global(.pop), :global(.veil) { animation: none; } }
</style>
