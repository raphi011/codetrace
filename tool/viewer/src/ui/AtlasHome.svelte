<script lang="ts">
  import { ArrowRight } from '@lucide/svelte';
  import { atlas, count, STATES } from '../lib/atlas.svelte';
  import { plain } from '../lib/markdown';
  import AtlasBar from './AtlasBar.svelte';
  import Command from './Command.svelte';
  import AtlasMap from './AtlasMap.svelte';
  import AtlasProof from './AtlasProof.svelte';

  // The whole project: how much is known of it, its parts, where to start, what much depends on, and what no test reaches.
  const A = atlas!, D = A.D, K = D.known, all = D.fns.map((_, i) => i), name = (i: number) => plain(D.fns[i].name), root = D.pkgs.find((p) => p.name === '.' || D.pkgs.length === 1);
  const part = $derived(D.fns.length ? K.recorded / D.fns.length : 0);
  const told = D.pkgs.map((p, i) => ({ id: 'p' + i, name: p.name === '.' ? D.module : p.name, doc: p.doc })).filter((p) => p.doc && p.doc !== root?.doc);
  // By package: what is known not to be reached. By reason: what isn't known.
  const dark = D.pkgs.map((p, i) => ({ id: 'p' + i, name: p.name === '.' ? D.module : p.name, fns: p.fns.filter((f) => D.fns[f].state === 'unreached') })).filter((p) => p.fns.length).sort((a, b) => b.fns.length - a.fns.length);
  const because = (is: string) => D.whys.map((why, k) => ({ why, fns: all.filter((f) => D.fns[f].state === is && D.fns[f].why === k) })).filter((w) => w.fns.length).sort((a, b) => b.fns.length - a.fns.length);
  const open = because('unknown'), apart = because('apart');
  const mute = D.fns.find((f) => f.state === 'unreached' && f.why >= 0), skipped = mute ? plain(A.why(mute)) : ''; // tests that were skipped, the same for all
  const FEW = 8; let more = $state<Record<string, boolean>>({});
  const some = <T,>(id: string, l: T[]) => (more[id] ? l : l.slice(0, FEW));
  // What was made to be read, by the kind of atlasPage in atlas.go. Each new kind needs a name here.
  const kinds = [{ id: 'path', name: 'Paths', says: 'Stories of tests in an order that introduces the project to someone new.' },
    { id: 'changes', name: 'Changes', says: 'What a branch, or work that isn’t committed, does differently, beside its diff. Each compares two states of the code, which can be others than the one of this map.' }].map((k) => ({ ...k, pages: D.pages.filter((p) => p.kind === k.id) })).filter((k) => k.pages.length);
  const hot = $derived(D.hot[A.by]), of = (i: number) => D.fns[i][hot.by], most = $derived(hot.fns.length ? of(hot.fns[0]) : 1);
  const link = 'font-mono text-[13px] wrap-anywhere text-left hover:text-accent hover:underline', h2 = 'text-[19px] leading-tight font-semibold tracking-tight';
</script>

{#snippet rest(id: string, n: number)}{#if n > FEW && !more[id]}<button class="mt-1 h-8 rounded-md px-1 text-[13px] font-medium text-accent hover:underline" onclick={() => (more[id] = true)}>Show all {n}</button>{/if}{/snippet}
{#snippet names(fns: number[], id: string)}<span class="flex flex-wrap gap-x-3 gap-y-0.5">{#each some(id, fns) as f (f)}<button class={link} title="{plain(D.fns[f].file)}:{D.fns[f].line}" onclick={() => A.show(f)}>{plain(D.fns[f].own)}</button>{/each}{#if fns.length > FEW && !more[id]}<button class="text-[13px] text-accent hover:underline" onclick={() => (more[id] = true)}>{fns.length - FEW} more</button>{/if}</span>{/snippet}

<h1 class="text-[28px] leading-tight font-semibold tracking-[-0.015em] wrap-anywhere">{plain(D.module || D.title)}</h1>
<p class="mt-1.5 text-[15px] text-mut">{D.lang.name}, {count(D.pkgs.length, 'package')}, {count(D.fns.length, 'function')}</p>
{#if root?.doc}<p class="mt-2 max-w-[75ch] text-[15px] leading-relaxed text-pretty">{plain(root.doc)}</p>{/if}

<section aria-label="How much is known" class="mt-6 grid gap-x-10 gap-y-6 rounded-xl border bg-surface px-5 py-4 md:grid-cols-2">
  <div>
    <h2 class="font-semibold">What tests reach</h2>
    <AtlasBar fns={all} class="mt-2.5 h-2.5" />
    {#if D.tool}<ul class="mt-2.5 grid grid-cols-2 gap-x-4 gap-y-1 text-[13px]">{#each STATES as s (s.id)}<li class="flex items-center gap-2" title={s.says}><span class="state-{s.id} size-2.5 shrink-0 rounded-full" aria-hidden="true"></span>{s.name}<span class="ml-auto text-mut tabular-nums">{(K.states[s.id] ?? 0).toLocaleString('en')}</span></li>{/each}</ul>
    {:else}<p class="mt-2 text-[13px] leading-relaxed text-mut">For {D.lang.name} only recordings tell. Functions that no recording has aren't on this map at all, and whether a test reaches them isn't known.</p>{/if}
    {#if K.stale || D.unlisted}<p class="mt-3 text-[13px] leading-relaxed">{K.stale ? `${count(K.stale, 'test has', 'tests have')} to run again, and what that reaches isn't known now.` : ''}{D.unlisted ? ' Files with tests have changed, so there may be tests that the index doesn’t know.' : ''}</p>{/if}
    {#if D.do.refresh}<div class="mt-1.5"><Command text={D.do.refresh} /></div>{/if}
  </div>
  <div>
    <h2 class="font-semibold">Who calls whom</h2>
    {#if D.tool}<div class="mt-2.5 h-2.5 overflow-hidden rounded-full bg-raised" role="img" aria-label="{Math.round(part * 100)}% of the functions have a recorded call"><div class="h-full bg-accent" style:width="{part * 100}%"></div></div>{/if}
    <p class="mt-2.5 text-[13px] leading-relaxed">Only recordings show it. {D.recordings.length ? `There ${D.recordings.length === 1 ? 'is' : 'are'} ${count(D.recordings.length, 'recording')}` : 'There is none yet'}{D.tool && D.recordings.length ? `, with calls of ${K.recorded.toLocaleString('en')} of the ${count(D.fns.length, 'function')} as they are now. ${K.taken} of ${count(K.tests, 'test has', 'tests have')} one that nothing is known to have changed since.` : '.'} <span class="text-mut">A call that no recording has may still happen.</span></p>
    {#if D.do.record}<div class="mt-2"><Command text={D.do.record} /></div>{/if}
    {#if D.do.next.length}<details class="mt-1.5 text-[13px] text-mut"><summary class="cursor-pointer hover:text-ink">Which tests it takes</summary><p class="mt-1 leading-relaxed">Chosen one after another: {D.do.how}.</p><ul class="mt-1">{#each D.do.next as n}<li class="flex justify-between gap-3"><span class="font-mono text-xs wrap-anywhere">{plain(D.tests[n.test].id)}</span><span class="shrink-0 tabular-nums">+{count(n.adds, 'function')}</span></li>{/each}</ul></details>{/if}
  </div>
</section>
{#each D.notes as n}<p class="mt-2 text-[13px] text-mut wrap-anywhere">{plain(n)}</p>{/each}

{#if D.fns.length}
<section class="mt-11"><h2 class="{h2} mb-5">Map</h2><AtlasMap /></section>

{#if told.length}<section class="mt-12"><h2 class={h2}>What the packages are</h2>
  <p class="mt-1 text-[13px] text-mut">In the words of their own comments.{told.length < D.pkgs.length ? ` ${count(D.pkgs.length - told.length, 'package has', 'packages have')} none.` : ''}</p>
  <dl class="mt-3">{#each some('told', told) as p (p.id)}<div class="grid gap-x-4 gap-y-0.5 border-t py-2 sm:grid-cols-[13rem_1fr]"><dt><button class="{link} font-medium" onclick={() => A.go(p.id)}>{plain(p.name)}</button></dt><dd class="min-w-0 leading-relaxed text-pretty wrap-anywhere">{plain(p.doc!)}</dd></div>{/each}</dl>{@render rest('told', told.length)}
</section>{/if}

<section class="mt-12"><h2 class={h2}>Where to start</h2>
  {#each kinds as k (k.id)}
    <h3 class="mt-4 font-semibold">{k.name}</h3><p class="mt-0.5 max-w-[75ch] text-[13px] leading-relaxed text-mut">{k.says}</p>
    <ul class="mt-2 grid gap-3">{#each some(k.id, k.pages) as p}<li class="min-w-0 rounded-lg border bg-surface px-4 py-3">
      {#if p.href}<a class="inline-flex items-center gap-1.5 text-[15px] font-semibold text-accent hover:underline" href={p.href}><span class="min-w-0 wrap-anywhere">{plain(p.title)}</span><ArrowRight size={15} class="shrink-0" aria-hidden="true" /></a>{:else}<p class="text-[15px] font-semibold wrap-anywhere">{plain(p.title)}</p>{/if}
      {#if p.about}<p class="mt-0.5 max-w-[75ch] leading-relaxed text-pretty wrap-anywhere">{plain(p.about)}</p>{/if}
      <p class="mt-0.5 text-[13px] {p.old ? 'text-warn' : 'text-mut'}">{plain(p.say)}</p>
      {#if !p.href}<div class="mt-2"><Command text={p.do} /></div>{/if}
    </li>{/each}</ul>{@render rest(k.id, k.pages.length)}
  {/each}
  {#if D.starts.length}<h3 class="mt-4 font-semibold">Programs begin here</h3><ul class="mt-1">{#each some('main', D.starts) as f (f)}<li class="flex flex-wrap items-baseline gap-x-3 border-t py-1.5"><button class={link} onclick={() => A.show(f)}>{plain(D.pkgs[D.fns[f].pkg].path)}</button><span class="font-mono text-xs text-mut">{plain(D.fns[f].file)}:{D.fns[f].line}</span></li>{/each}</ul>{@render rest('main', D.starts.length)}{/if}
  {#if D.flows.length}
    <h3 class="mt-5 font-semibold">Main flows</h3>
    <p class="mt-0.5 max-w-[75ch] text-[13px] leading-relaxed text-mut">Calls from outside, such as from a test, that ran the most different functions, with what they called in other packages, in the order it began.</p>
    <div class="mt-3 grid gap-4 lg:grid-cols-2">{#each D.flows as f, k (k)}
      <article class="min-w-0 rounded-lg border px-4 py-3">
        <p><button class="{link} text-[14px]! font-semibold" onclick={() => A.show(f.fn)}>{name(f.fn)}</button></p>
        <p class="flex flex-wrap items-baseline gap-x-2 text-[13px] text-mut">ran {count(f.runs, 'function')} <AtlasProof recording={f.recording} call={f.call} old={f.old} /></p>
        <ol class="mt-2">{#each more['f' + k] ? f.steps : f.steps.slice(0, FEW + 2) as s}<li class="flex items-baseline gap-2 border-l py-0.5 leading-5" style:margin-left="{(s.deep - 1) * 14}px" style:padding-left="10px"><button class={link} onclick={() => A.show(s.fn)}>{name(s.fn)}</button><span class="shrink-0 text-xs text-mut">{s.go ? D.lang.task || 'task' : ''}{s.n > 1 ? ` ×${s.n}` : ''}</span></li>{/each}</ol>
        {#if f.steps.length > FEW + 2 && !more['f' + k]}<button class="mt-1 text-[13px] font-medium text-accent hover:underline" onclick={() => (more['f' + k] = true)}>{f.steps.length - FEW - 2 + (f.more ?? 0)} more steps</button>{:else if f.more}<p class="mt-1 text-[13px] text-mut">{count(f.more, 'more step')} in the recording</p>{/if}
      </article>{/each}</div>
  {/if}
  {#if D.doors.length}
    <h3 class="mt-6 font-semibold">Called from outside only</h3>
    <p class="mt-0.5 max-w-[75ch] text-[13px] leading-relaxed text-mut">By a test or code that isn't recorded, and by no function that a recording has. Entry points are among them, and functions that a test calls directly.</p>
    <ul class="mt-1.5">{#each some('doors', D.doors) as f (f)}<li class="flex flex-wrap items-baseline gap-x-3 border-t py-1.5"><button class={link} onclick={() => A.show(f)}>{name(f)}</button><span class="font-mono text-xs text-mut wrap-anywhere">{plain(D.fns[f].file)}:{D.fns[f].line}</span></li>{/each}</ul>{@render rest('doors', D.doors.length)}
  {/if}
  {#if !D.flows.length && !D.doors.length}<p class="mt-2 text-[15px] leading-relaxed text-mut">Entry points and flows come from recordings, and {D.recordings.length ? 'those that are here show none' : 'there is none yet'}.{D.do.record ? ' The command above makes some.' : ''}</p>{/if}
</section>

<section class="mt-12"><div class="flex flex-wrap items-center gap-x-5 gap-y-2"><h2 class={h2}>Hot spots</h2>
  <div class="flex rounded-lg bg-raised p-0.5" role="group" aria-label="Measure">{#each D.hot as h, k (h.by)}<button class="h-7 rounded-md px-3 text-[13px] font-medium {A.by === k ? 'bg-bg text-ink shadow-sm' : 'text-mut hover:text-ink'}" aria-pressed={A.by === k} onclick={() => (A.by = k)}>Most {h.by}</button>{/each}</div></div>
  <p class="mt-2 text-[13px] text-mut">Counted are {hot.say}.</p>
  {#if hot.fns.length}<ol class="mt-2">{#each hot.fns as f (f)}<li class="flex items-center gap-3 border-t py-1.5"><span class="w-12 shrink-0 text-right text-[13px] tabular-nums">{of(f).toLocaleString('en')}</span><span class="h-1.5 w-24 shrink-0 max-sm:hidden" aria-hidden="true"><span class="block h-full rounded-full bg-mut/60" style:width="{(of(f) / most) * 100}%"></span></span><button class={link} onclick={() => A.show(f)}>{name(f)}</button></li>{/each}</ol>
  {:else}<p class="mt-2 text-mut">No function has more than one.</p>{/if}
</section>

{#if D.tool}<section class="mt-12"><h2 class={h2}>What no test reaches</h2>
  {#if dark.length}<p class="mt-1 text-[13px] text-mut">All tests are known and up to date, and none runs {K.states.unreached === 1 ? 'it' : 'these'}.{skipped ? ` But ${skipped}.` : ''}</p>
    <dl class="mt-3">{#each some('dark', dark) as p (p.id)}<div class="grid gap-x-4 gap-y-0.5 border-t py-2 sm:grid-cols-[13rem_1fr]"><dt><button class="{link} font-medium" onclick={() => A.go(p.id)}>{plain(p.name)}</button> <span class="text-xs text-mut">{p.fns.length}</span></dt><dd class="min-w-0">{@render names(p.fns, p.id)}</dd></div>{/each}</dl>{@render rest('dark', dark.length)}
  {:else}<p class="mt-1 text-[15px] text-mut">{K.states.unknown || K.states.apart ? 'Of no function it is certain. Those below may be among them.' : 'Each function is reached.'}</p>{/if}
</section>{/if}
{#if apart.length}<section class="mt-12"><h2 class={h2}>What only a program could reach that a test starts</h2>
  <p class="mt-1 text-[13px] text-mut">No test reaches {K.states.apart === 1 ? 'it' : 'these'} in its own process. Nobody sees what the programs do that some tests start.</p>
  <dl class="mt-3">{#each some('apart', apart) as w, k (k)}<div class="border-t py-2"><dt class="leading-relaxed wrap-anywhere">{plain(w.why).replace(/^no test reaches it in its own process\. /, '')} <span class="text-xs text-mut">{count(w.fns.length, 'function')}</span></dt><dd class="mt-0.5">{@render names(w.fns, 'a' + k)}</dd></div>{/each}</dl>{@render rest('apart', apart.length)}
</section>{/if}
{#if open.length || D.dark.length}<section class="mt-12"><h2 class={h2}>What isn't known</h2>
  <p class="mt-1 text-[13px] text-mut">Whether a test reaches {K.states.unknown === 1 ? 'this function' : 'these functions'}, and why nobody can tell.</p>
  <dl class="mt-3">{#each some('open', open) as w, k (k)}<div class="border-t py-2"><dt class="leading-relaxed wrap-anywhere">{plain(w.why) || 'No reason was given'} <span class="text-xs text-mut">{count(w.fns.length, 'function')}</span></dt><dd class="mt-0.5">{@render names(w.fns, 'w' + k)}</dd></div>{/each}</dl>{@render rest('open', open.length)}
  {#if D.dark.length}<h3 class="mt-3 font-semibold">Files that weren't looked at</h3><ul class="mt-1">{#each some('files', D.dark) as f}<li class="border-t py-1.5 text-[13px] wrap-anywhere">{plain(f)}</li>{/each}</ul>{@render rest('files', D.dark.length)}{/if}
</section>{/if}

{#if D.recordings.length}<section class="mt-12"><h2 class={h2}>Recordings</h2>
  {#if A.behaviour()}<p class="mt-1 text-[13px] text-mut">Put together by function: <a class="text-accent hover:underline" href={A.behaviour()}>what each one was given and what came of it</a>.</p>{/if}
  <ul class="mt-3">{#each some('recs', D.recordings) as r, k (k)}<li class="flex flex-wrap items-baseline gap-x-3 border-t py-1.5"><AtlasProof recording={k} call={-1} /><span class="text-[13px] text-mut wrap-anywhere">{count(r.calls, 'call')}, {r.date}{(r.age.says ?? []).map((s) => ', ' + plain(s)).join('')}{r.failed ? ', the test failed' : ''}{r.checked ? (r.differs ? `, differs from the coverage in ${count(r.differs, 'place')}` : '') : ', not checked'}{r.test ? '' : ', of a test that the index can’t tell'}</span></li>{/each}</ul>{@render rest('recs', D.recordings.length)}
</section>{/if}
{:else}<p class="mt-8 text-[15px] leading-relaxed">The index has no functions yet.{D.tool ? '' : ' Record a test, and this page shows what it called.'}</p>{/if}
