<script lang="ts">
  import { ArrowRight, Check, CircleCheck, TriangleAlert } from '@lucide/svelte';
  import { licences } from '../lib/licences.svelte';
  import { facts, path, reach } from '../lib/path.svelte';
  import Command from './Command.svelte';
  import Where from './Where.svelte';

  // The first page of a path: its stops with what each teaches. The words are the author's, and what recordings show stands apart from them.
  const d = path.data!, parts = d.parts ?? [], left = parts.filter((p) => !(p.told + p.ran)), some = parts.filter((p) => p.told + p.ran);
  const n = path.open.length, needs = (state: string) => !['ready', 'lost', 'doubt', 'look'].includes(state), behind = path.stops.filter((s) => needs(s.state)).length, go = $derived(path.next);
  // What all packages have in front, such as the module, is only in the way. The whole name is in the title.
  const base = parts.length > 1 ? parts.map((p) => p.pkg).reduce((a, b) => { let k = 0; while (k < a.length && a[k] === b[k]) k++; return a.slice(0, k); }).replace(/[^/.:]*$/, '') : '';
  const own = (p: string) => (p.startsWith(base) ? p.slice(base.length) : p), list = (l: string[]) => l.map(own).join(', ');
</script>

<svelte:window onpageshow={() => path.load()} />

<div class="min-h-0 flex-1 overflow-y-auto">
  <main class="mx-auto max-w-[860px] px-4 pt-6 pb-24 sm:px-8 sm:pt-8">
    <Where map={d.map ? { name: d.project, href: d.map } : null} />
    <header>
        <h1 class="text-[28px] leading-tight font-semibold tracking-[-0.015em] text-balance wrap-anywhere">{d.title}</h1>
        {#if d.about}<p class="mt-3 max-w-[62ch] text-[17px] leading-[1.6] text-pretty whitespace-pre-line wrap-anywhere">{d.about}</p>{/if}
    </header>

    {#if n}
      <div class="mt-7 flex flex-wrap items-center gap-x-5 gap-y-3">
        {#if go >= 0}<a href={path.href(go)} class="flex h-10 max-w-full items-center gap-2 rounded-lg bg-accent px-4 text-[15px] font-medium text-accent-ink"><span class="truncate">{path.read ? 'Go on' : 'Start'}: {path.stops[go].title}</span><ArrowRight size={16} class="shrink-0" aria-hidden="true" /></a>
        {:else if d.map}<a href={d.map} class="flex h-10 items-center gap-2 rounded-lg border px-4 text-[15px] font-medium hover:bg-surface">Look around on the map<ArrowRight size={16} class="shrink-0" aria-hidden="true" /></a>{/if}
        <p class="text-[15px] text-mut tabular-nums" aria-live="polite">{path.read === n ? 'You have read all of it' : `${path.read} of ${n} read`}{n < path.stops.length ? `, ${path.stops.length - n} can’t be read here` : ''}</p>
      </div>
    {/if}

    {#if behind > 1}<div class="mt-7 max-w-[66ch] text-[13px]"><p class="flex gap-2 leading-relaxed"><TriangleAlert size={14} class="mt-1 shrink-0 text-warn" aria-hidden="true" />{behind} stops are out of date or can’t be read here, each says why. This records them, and adds the stories that are there:</p><div class="mt-1.5 pl-[22px]"><Command text={d.do} /></div></div>{/if}

    <ol class="mt-8 border-t">
      {#each path.stops as s, i (s.key)}
        {const done = $derived(path.has(i))}
        <li class="flex gap-3 border-b py-6 sm:gap-5">
          <span class="mt-0.5 grid size-7 shrink-0 place-items-center rounded-full text-[13px] font-semibold tabular-nums {done ? 'bg-accent text-accent-ink' : s.href ? 'bg-raised' : 'border border-dashed text-mut'}">{#if done}<Check size={15} strokeWidth={2.5} aria-hidden="true" /><span class="sr-only">{i + 1}, read</span>{:else}{i + 1}{/if}</span>
          <div class="min-w-0 flex-1">
            <div class="flex items-start gap-3">
              <h2 class="min-w-0 flex-1 text-[19px] leading-snug font-semibold text-pretty wrap-anywhere">{#if s.href}<a href={path.href(i)} class="decoration-1 underline-offset-4 hover:underline">{s.title}</a>{:else}{s.title}{/if}</h2>
              {#if s.href}<button class="h-7 shrink-0 rounded-md px-2 text-[13px] text-mut hover:bg-raised hover:text-ink" aria-label="{done ? 'Mark as not read' : 'Mark as read'}: {s.title}" onclick={() => path.mark(i, !done)}>{done ? 'Mark as not read' : 'Mark as read'}</button>{/if}
            </div>
            {#if s.teaches}<p class="mt-1.5 max-w-[62ch] text-[15px] leading-relaxed text-pretty whitespace-pre-line wrap-anywhere">{s.teaches}</p>{/if}
            {#if s.before || s.why}
              <dl class="mt-3 grid max-w-[66ch] gap-x-4 gap-y-1.5 text-[14px] leading-relaxed sm:grid-cols-[6.5rem_1fr]">
                {#if s.before}<dt class="font-medium text-mut">Know before</dt><dd class="wrap-anywhere">{s.before}</dd>{/if}
                {#if s.why}<dt class="font-medium text-mut">Why here</dt><dd class="wrap-anywhere">{s.why}</dd>{/if}
              </dl>
            {/if}
            {#if s.href}
              <div class="mt-4 flex gap-2 text-[13px] leading-relaxed text-mut">
                <CircleCheck size={14} class="mt-1 shrink-0" aria-hidden="true" />
                <div class="min-w-0">
                  <p class="wrap-anywhere"><span class="font-medium">Recorded:</span> {facts(s)}.{#if s.newPkgs.length}{' '}{i ? 'First in' : 'In'} <span class="font-mono text-xs text-ink" title={s.newPkgs.join(', ')}>{list(s.newPkgs)}</span>.{/if}</p>
                  <details class="mt-0.5"><summary class="cursor-pointer hover:text-ink">{s.steps.length} {s.steps.length === 1 ? 'step' : 'steps'}</summary><ol class="mt-1 list-decimal pl-5">{#each s.steps as x}<li class="wrap-anywhere">{x}</li>{/each}</ol></details>
                </div>
              </div>
            {/if}
            {#if s.say?.length || !s.href}
              <div class="mt-2 flex gap-2 text-[13px] leading-relaxed">
                <TriangleAlert size={14} class="mt-1 shrink-0 text-warn" aria-hidden="true" />
                <div class="min-w-0">
                  {#if s.state === 'stale'}<p class="font-medium">The code has changed since this was recorded, so the story may be out of date.</p>{:else if s.state === 'doubt'}<p class="font-medium">A later run doesn’t bear out this story.</p>{:else if s.state === 'look'}<p class="font-medium">This story can be about other calls than its author meant.</p>{:else if !s.href}<p class="font-medium">{s.state === 'none' ? 'It isn’t recorded on this machine, so there is no story to read.' : 'There is no story to read here.'}</p>{/if}
                  {#each s.say ?? [] as x}<p class="text-mut wrap-anywhere">{x[0].toUpperCase() + x.slice(1)}.</p>{/each}
                  {#if needs(s.state) && behind === 1}<div class="mt-1.5"><Command text={d.do} /></div>{/if}
                </div>
              </div>
            {/if}
          </div>
        </li>
      {/each}
    </ol>
    <p class="mt-4 max-w-[70ch] text-[13px] leading-relaxed text-mut">What a stop teaches, what to know before it and why it's here are the words of who made this path. What is recorded, and all below, was worked out from the recordings and the tests.</p>

    {#if parts.length || d.notes?.length}
      <section aria-labelledby="reach" class="mt-12">
        <h2 id="reach" class="text-[19px] leading-tight font-semibold tracking-tight">What this path leaves out</h2>
        {#if left.length}
          <ul class="mt-3">
            {#each left as p (p.pkg)}<li class="border-t py-2.5 leading-relaxed"><span class="font-mono text-[13px] font-semibold wrap-anywhere" title={p.pkg}>{own(p.pkg)}</span> <span class="text-mut wrap-anywhere">{p.fns} {p.fns === 1 ? 'function' : 'functions'}: {reach(p)}</span></li>{/each}
          </ul>
        {:else if some.length}<p class="mt-2 leading-relaxed text-mut">It reaches something in every package that codetrace knows.</p>{/if}
        {#if some.length}
          <h3 class="mt-6 text-[15px] font-semibold">Functions in the packages it reaches</h3>
          <ul class="mt-2">
            {#each some as p (p.pkg)}
              <li class="grid items-center gap-x-4 gap-y-1 border-t py-2 sm:grid-cols-[minmax(0,1fr)_7rem_19rem]">
                <span class="font-mono text-[13px] wrap-anywhere" title={p.pkg}>{own(p.pkg)}</span>
                <span class="flex h-1.5 overflow-hidden rounded-full bg-raised" aria-hidden="true"><span class="bg-accent" style:width="{(100 * p.told) / p.fns}%"></span><span class="bg-accent/40" style:width="{(100 * p.ran) / p.fns}%"></span></span>
                <span class="text-[13px] text-mut tabular-nums">{reach(p)}</span>
              </li>
            {/each}
          </ul>
        {/if}
        {#each d.notes ?? [] as x}<p class="mt-3 text-[13px] leading-relaxed text-mut wrap-anywhere">{x}</p>{/each}
      </section>
    {/if}
    <button class="mt-12 text-xs text-mut hover:text-ink" onclick={() => licences.show()}>Licences</button>
  </main>
</div>
