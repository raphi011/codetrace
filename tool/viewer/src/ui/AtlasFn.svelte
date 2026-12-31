<script lang="ts">
  import { DropdownMenu } from 'bits-ui';
  import { ArrowRight, Check, ChevronDown, SquareArrowOutUpRight } from '@lucide/svelte';
  import { atlas, byTests, count, STATES, type AEdge } from '../lib/atlas.svelte';
  import { command, editors, link, type Editor } from '../lib/editors.svelte';
  import type { Kind } from '../lib/lexer';
  import { plain } from '../lib/markdown';
  import type { Model } from '../lib/model';
  import { viewer } from '../lib/viewer.svelte';
  import Command from './Command.svelte';
  import AtlasEdge from './AtlasEdge.svelte';
  import AtlasProof from './AtlasProof.svelte';

  // One function: what is known of its tests, who calls it and whom it calls, its recordings and its source.
  let { i }: { i: number } = $props();
  const A = atlas!, D = A.D, f = $derived(D.fns[i]), is = $derived(STATES.find((s) => s.id === f.state)!), why = $derived(A.why(f)), src = $derived(A.source(i));
  const now = $derived(f.hits.filter((h) => !h.old)), was = $derived(f.hits.filter((h) => h.old && !h.undated)), undated = $derived(f.hits.filter((h) => h.undated)), best = $derived(now.find((h) => h.test >= 0));
  const ink: Partial<Record<Kind, string>> = { com: 't-com', str: 't-str', raw: 't-str', num: 't-num', key: 't-key', op: 't-op' };
  const place = $derived({ file: f.file, line: f.line, col: 1 }), root = { T: { root: D.root } } as unknown as Model, ed = $derived(editors.pick(viewer.editor)), path = $derived(`${f.file}:${f.line}`);
  function open(e: Editor) { viewer.editor = e.id; viewer.keepUi(); if (e.url) { const a = document.createElement('a'); a.href = link(e, root, place); a.click(); } else void A.copy(command(e, root, place)); }
  const LONG = 60; let all = $state(false); $effect.pre(() => { void i; all = false; });
  const sides = $derived<{ name: string; none: string; edges: AEdge[]; out: boolean }[]>([{ name: 'Called by', none: 'No recording has a call of it.', edges: A.callers(i), out: false }, { name: 'Calls', none: 'No recording has a call that it makes.', edges: A.callees(i), out: true }]);
  const part = 'flex h-7 items-center text-[13px] font-medium text-mut hover:bg-raised hover:text-ink';
</script>

<h2 class="font-mono text-[15px] leading-snug font-semibold wrap-anywhere">{plain(f.name)}</h2>
<div class="mt-1 flex flex-wrap items-center gap-x-2">
  <span class="font-mono text-xs text-mut wrap-anywhere">{plain(path)}</span>
  {#if !f.old}<span class="flex shrink-0" role="group" aria-label="Open in an editor">
    {#if ed}<button class="{part} gap-1.5 rounded-l-md px-1.5" title="{ed.url ? 'Open in' : 'Copy the command for'} {ed.name}" onclick={() => open(ed!)}>{#if A.copied && A.copied === command(ed, root, place)}<Check size={13} class="text-accent" />Copied{:else}<SquareArrowOutUpRight size={13} aria-hidden="true" />{ed.name}{/if}</button>{/if}
    <DropdownMenu.Root><DropdownMenu.Trigger class="{part} gap-1 rounded-md px-1" aria-label="Choose an editor">{#if !ed}Open{/if}<ChevronDown size={13} aria-hidden="true" /></DropdownMenu.Trigger>
      <DropdownMenu.Portal><DropdownMenu.Content align="end" sideOffset={4} collisionPadding={8} class="pop z-50 max-h-[70vh] w-64 overflow-y-auto rounded-xl border bg-bg p-1.5 text-[13px] shadow-pop outline-none">
        {#each editors.list as e (e.id)}<DropdownMenu.Item class="flex min-h-8 cursor-pointer items-center gap-3 rounded-md px-2.5 py-1 data-highlighted:bg-raised" onSelect={() => open(e)}><span class="flex-1">{e.name}</span>{#if !e.url}<span class="text-xs text-mut">copies the command</span>{/if}</DropdownMenu.Item>{/each}
        <DropdownMenu.Item class="flex min-h-8 cursor-pointer items-center rounded-md px-2.5 py-1 data-highlighted:bg-raised" onSelect={() => A.copy(path)}>Copy path and line</DropdownMenu.Item>
      </DropdownMenu.Content></DropdownMenu.Portal></DropdownMenu.Root>
  </span>{/if}
</div>

<section class="mt-4">
  <p class="flex items-start gap-2 leading-relaxed"><span class="state-{f.state} mt-1.5 size-2.5 shrink-0 rounded-full" aria-hidden="true"></span><span class="min-w-0 wrap-anywhere"><strong class="font-semibold">{f.state === 'reached' ? `Reached by ${byTests(f)}` : f.state === 'unreached' ? 'No test reaches it' : f.state === 'start' ? 'Only runs before or after the tests' : f.state === 'apart' ? 'No test reaches it in its own process' : 'Unknown'}</strong>{#if f.state === 'apart'}{plain(why).replace(/^no test reaches it in its own process/, '')}.{:else if why}: {plain(why)}{:else if f.state !== 'reached'}. {is.says}.{/if}</span></p>
  {#if f.state === 'reached' && D.unlisted}<p class="mt-1 pl-4.5 text-[13px] text-mut">Files with tests have changed, so there may be more.</p>{/if}
  {#snippet hit(h: (typeof f.hits)[number])}
    <li class="flex flex-wrap items-baseline gap-x-2 border-t py-1.5 leading-snug">
      <span class="font-mono text-[13px] wrap-anywhere">{h.test < 0 ? 'a test that the index can’t tell' : plain(D.tests[h.test].id)}</span>
      <span class="text-xs text-mut">{h.of ? `runs ${h.ran} of ${count(h.of, 'piece')}` : h.old ? '' : 'seen in a recording'}{h.test >= 0 && D.tests[h.test].result && D.tests[h.test].result !== 'passed' ? ', ' + D.tests[h.test].result : ''}</span>
      {#if h.recording >= 0}<AtlasProof recording={h.recording} call={h.call} />{/if}
    </li>
  {/snippet}
  {#if now.length}<ul class="mt-2">{#each now as h}{@render hit(h)}{/each}</ul>{/if}
  {#if was.length}<p class="mt-3 text-[13px] text-mut">Before something changed, so they don't count:</p><ul class="mt-1 opacity-70">{#each was as h}{@render hit(h)}{/each}</ul>{/if}
  {#if undated.length}<p class="mt-3 text-[13px] text-mut">Only recordings have it, and nobody knows whether something changed since:</p><ul class="mt-1 opacity-70">{#each undated as h}{@render hit(h)}{/each}</ul>{/if}
  {#if f.more}<p class="mt-1 text-[13px] text-mut">{f.more} more: codetrace find lists them.</p>{/if}
  {#if f.maybe}<p class="mt-1 text-[13px] text-mut">Of {count(f.maybe, 'more test')} nobody can tell.</p>{/if}
</section>

{#each sides as s (s.name)}
  <section class="mt-5"><h3 class="font-semibold">{s.name}{#if s.edges.length}<span class="ml-1.5 font-normal text-mut">{s.edges.length}</span>{/if}</h3>
    {#if s.edges.length}<ul class="mt-1">{#each s.edges.slice(0, 50) as e}<li class="border-t py-1.5"><AtlasEdge {e} show={s.out ? 'to' : 'from'} /></li>{/each}</ul>{#if s.edges.length > 50}<p class="text-[13px] text-mut">… {s.edges.length - 50} more</p>{/if}
    {:else}<p class="mt-0.5 text-[13px] text-mut">{s.none} That doesn't prove that there is none.</p>{/if}
  </section>
{/each}

<section class="mt-5"><h3 class="font-semibold">What it did</h3>
  <p class="mt-0.5 text-[13px] text-mut">{f.seen.length ? 'What it was given and what came of it, over all recordings.' : 'No recording has a call of it. Its page says which lines no test runs, and which tests to record.'}</p>
  {#if A.behaviour(i)}<a class="mt-1 inline-flex items-center gap-1 text-[13px] font-medium text-accent hover:underline" href={A.behaviour(i)}>{f.seen.length ? 'See what it did' : 'Open its page'}<ArrowRight size={13} aria-hidden="true" /></a>{:else}<div class="mt-1.5"><Command text={A.makes(i)} /></div>{/if}
</section>

<section class="mt-5"><h3 class="font-semibold">Recordings{#if f.seen.length}<span class="ml-1.5 font-normal text-mut">{f.seen.length + f.fewer}</span>{/if}</h3>
  {#if f.seen.length}<ul class="mt-1">{#each f.seen as s}<li class="flex flex-wrap items-baseline gap-x-2 border-t py-1.5"><AtlasProof recording={s.recording} call={s.call} old={!!s.old} /><span class="text-xs text-mut wrap-anywhere">{count(s.calls, 'call')}{D.recordings[s.recording].failed ? ', the test failed' : ''}{D.recordings[s.recording].checked ? '' : ', not checked'}{s.old ? ': ' + plain(s.old) : ''}</span></li>{/each}</ul>{#if f.fewer}<p class="text-[13px] text-mut">… {f.fewer} more</p>{/if}
  {:else}<p class="mt-0.5 text-[13px] text-mut">None has a call of it.{best ? ' This records its best test:' : ''}</p>{#if best}<div class="mt-1.5"><Command text={D.tests[best.test].do} /></div>{/if}{/if}
</section>

<section class="mt-5"><h3 class="font-semibold">Source</h3>
  {#if src}
    <div class="mt-1.5 overflow-x-auto rounded-lg border bg-surface py-2 font-mono text-xs leading-5">
      {#each all ? src : src.slice(0, LONG) as l (l.line)}<div class="flex w-max min-w-full"><span class="sticky left-0 w-11 shrink-0 bg-surface pr-3 text-right text-mut select-none">{l.line}</span><span class="pr-4 whitespace-pre">{#each l.toks as t}<span class={ink[t.k]}>{t.t}</span>{/each}</span></div>{/each}
    </div>
    {#if src.length > LONG && !all}<button class="mt-1 h-8 rounded-md px-2 text-[13px] font-medium text-accent hover:bg-raised" onclick={() => (all = true)}>Show {src.length - LONG} more lines</button>{/if}
  {:else}<p class="mt-0.5 text-[13px] text-mut">{f.old ? 'It has changed since it was recorded, so nobody knows where it is now. Its recordings have the code as it was.' : 'This page has no room for the source of this file.'}</p>{/if}
</section>
