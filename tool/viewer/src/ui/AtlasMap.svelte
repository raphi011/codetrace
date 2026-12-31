<script lang="ts">
  import { Folder } from '@lucide/svelte';
  import { arrange, atlas, byTests, count, MOST_LINES, type Box, type Line, type Unit } from '../lib/atlas.svelte';
  import { plain } from '../lib/markdown';
  import AtlasBar from './AtlasBar.svelte';

  // The parts of what is shown and the recorded calls between them, callers above. With many lines only those of one box are drawn at a time.
  const A = atlas!;
  let width = $state(900), over = $state('');
  const W = $derived(width < 520 ? Math.floor((width - 16) / 2) : 176), parts = $derived(A.parts), H = $derived(parts.some((u) => above(u)) ? 72 : 58), lines = $derived(A.lines), L = $derived(arrange(parts, lines, width, W, H));
  const few = $derived(lines.length <= MOST_LINES), at = $derived(L.at.has(over) ? over : ''), near = $derived(new Set(lines.filter((l) => l.from === at || l.to === at).flatMap((l) => [l.from, l.to])));
  const drawn = $derived(few ? lines : lines.filter((l) => l.from === at || l.to === at));
  const base = $derived(A.unit?.kind === 'folder' ? A.unit.name : A.base);
  /** What is above a box's name: its folder, below the one that is shown. */
  const above = (u: Unit) => { if (u.kind === 'function' || u.kind === 'file') return ''; const s = plain(u.name).slice(0, -u.short.length); return s.startsWith(base) ? s.slice(base.length).replace(/^[/.]/, '') : s; };
  const holds = (u: Unit) => (u.kind === 'folder' ? count(u.pkgs, 'package') : u.kind === 'function' ? (A.D.fns[u.fns[0]].state === 'reached' ? byTests(A.D.fns[u.fns[0]]) : A.D.fns[u.fns[0]].state === 'unreached' ? 'no test' : A.D.fns[u.fns[0]].state === 'unknown' ? 'unknown' : A.D.fns[u.fns[0]].state === 'apart' ? 'perhaps by a program' : 'no test') : count(u.fns.length, 'function'));
  const doc = (u: Unit) => { const d = u.kind === 'package' ? A.D.pkgs[+u.id.slice(1)].doc : ''; return d ? '\n' + plain(d) : ''; };
  /** Whether a line straight down would run behind a box between the two, and so look like one from there. */
  const blocked = (x1: number, y1: number, x2: number, y2: number) => L.boxes.some((b) => b.y > y1 && b.y + H < y2 && [0, 0.5, 1].some((t) => { const x = x1 + (x2 - x1) * ((b.y + t * H - y1) / (y2 - y1)); return x > b.x - 4 && x < b.x + W + 4; }));
  function path(l: Line) {
    const a = L.at.get(l.from)!, b = L.at.get(l.to)!; if (L.flow) return across(a, b); const x1 = a.x + W / 2, x2 = b.x + W / 2, down = b.y > a.y, bulge = 26 + Math.min(110, Math.abs(b.y - a.y) / 9);
    if (down && !blocked(x1, a.y + H, x2, b.y)) { const y1 = a.y + H, y2 = b.y - 2, d = Math.max(20, (y2 - y1) / 2); return `M${x1} ${y1}C${x1} ${y1 + d} ${x2} ${y2 - d} ${x2} ${y2}`; }
    // Around what is in between: on the left if it goes down, and on the right if it goes up, against the order.
    const y1 = a.y + H / 2, y2 = b.y + H / 2; if (down) { const x = Math.max(-14, Math.min(a.x, b.x) - bulge); return `M${a.x} ${y1}C${x} ${y1} ${x} ${y2} ${b.x - 2} ${y2}`; }
    const x = Math.min(width + 14, Math.max(a.x, b.x) + W + bulge); return `M${a.x + W} ${y1}C${x} ${y1} ${x} ${y2} ${b.x + W + (b.unit.kind === 'folder' ? 5 : 2)} ${y2}`;
  }
  /** The same if the boxes go from left to right in bands: to the next one, over those in between, or below them if it goes back. */
  function across(a: Box, b: Box) {
    const x1 = a.x + W / 2, x2 = b.x + W / 2, by = b.col! - a.col!;
    if (a.band !== b.band) {
      const down = b.band! > a.band!, y1 = down ? a.y + H : a.y, y2 = down ? b.y - 2 : b.y + H + 2, d = (y2 - y1) / 2;
      // Past a band in between, where the boxes leave room, so that it doesn't look like a line of one of these.
      if (Math.abs(b.band! - a.band!) > 1) { const g = b.col ? b.x - L.flow / 2 : b.x + W + L.flow / 2, s = down ? 1 : -1, o = g < x2 ? -30 : 30; return `M${x1 + o} ${y1}C${x1 + o} ${y1 + 22 * s} ${g} ${y1 + 6 * s} ${g} ${y1 + 34 * s}L${g} ${y2 - 34 * s}C${g} ${y2 - 6 * s} ${x2 + o} ${y2 - 24 * s} ${x2 + o} ${y2}`; }
      return `M${x1} ${y1}C${x1} ${y1 + d} ${x2} ${y2 - d} ${x2} ${y2}`;
    }
    if (by === 1) { const y1 = a.y + H / 2, y2 = b.y + H / 2, x = (a.x + W + b.x) / 2; return `M${a.x + W} ${y1}C${x} ${y1} ${x} ${y2} ${b.x - 2} ${y2}`; }
    if (by > 1) { const y = Math.min(a.y, b.y) - 14 - by * 8; return `M${x1 + 20} ${a.y}C${x1 + 50} ${y} ${x2 - 50} ${y} ${x2 - 20} ${b.y - 2}`; }
    const y = Math.max(a.y, b.y) + H + 14 - by * 8; return `M${x1 - 20} ${a.y + H}C${x1 - 50} ${y} ${x2 + 50} ${y} ${x2 + 20} ${b.y + H + 2}`;
  }
  const says = (l: Line) => `${plain(A.units.get(l.from)!.short)} calls ${plain(A.units.get(l.to)!.short)}: ${l.n ? count(l.n, 'pair') + ' of functions' : 'only before a change'}`;
</script>

<div bind:clientWidth={width} class="relative" style:height="{L.h + 12}px" role="group" aria-label="Map" onpointerleave={() => (over = '')}>
  <svg class="absolute inset-0 overflow-visible" {width} height={L.h} aria-hidden="true">
    <defs>{#each ['ink', 'accent'] as c}<marker id="to-{c}" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="9" markerHeight="9" markerUnits="userSpaceOnUse" orient="auto"><path d="M0 0.5L7 4L0 7.5z" fill="var(--{c === 'ink' ? 'mut' : c})" /></marker>{/each}</defs>
    {#each drawn as l (l.from + '_' + l.to)}
      {const on = $derived(l.from === at || l.to === at)}
      <g class="transition-opacity" opacity={on ? 1 : at ? 0.12 : 0.5}>
        <path d={path(l)} fill="none" stroke={on ? 'var(--accent)' : 'var(--mut)'} stroke-width={Math.min(3, 1.1 + Math.log2(Math.max(1, l.n)) * 0.35)} stroke-dasharray={l.n ? undefined : '4 4'} marker-end="url(#to-{on ? 'accent' : 'ink'})" />
        <!-- A thin line is hard to press. The same list is below a package's name, for the keyboard. -->
        <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
        <path d={path(l)} fill="none" stroke="transparent" stroke-width="14" class="cursor-pointer" onclick={() => A.list(l)}><title>{says(l)}. Click for the calls</title></path>
      </g>
    {/each}
  </svg>
  {#if L.apart >= 0 && lines.length}<p class="absolute inset-x-0 text-xs text-mut" style:top="{L.apart}px">No recording has a call between these and others:</p>{/if}
  {#each L.boxes as b (b.unit.id)}
    <button class="absolute flex flex-col justify-between rounded-lg border bg-surface px-2.5 py-2 text-left transition-opacity hover:border-accent focus-visible:border-accent {b.unit.kind === 'folder' ? 'shadow-[3px_3px_0_-1px_var(--bg),3px_3px_0_0_var(--line)]' : ''} {at && !near.has(b.unit.id) && at !== b.unit.id ? 'opacity-40' : ''}"
      style:left="{b.x}px" style:top="{b.y}px" style:width="{W}px" style:height="{H}px" title="{plain(b.unit.name)}, {holds(b.unit)}{doc(b.unit)}" onpointerenter={() => (over = b.unit.id)} onfocus={() => (over = b.unit.id)} onblur={() => (over = '')} onclick={() => A.open(b.unit.id)}>
      <span class="block w-full min-w-0">{#if H > 60}<span class="block h-3.5 truncate font-mono text-[11px] leading-3.5 text-mut">{above(b.unit)}</span>{/if}<span class="flex items-center gap-1.5">{#if b.unit.kind === 'folder'}<Folder size={13} class="shrink-0 text-mut" aria-hidden="true" />{/if}<span class="truncate font-mono text-[13px] leading-4.5 font-medium">{plain(b.unit.short)}</span></span></span>
      <span class="flex w-full items-center gap-2"><AtlasBar fns={b.unit.fns} class="h-1.5 flex-1" /><span class="shrink-0 text-[11px] leading-3.5 text-mut tabular-nums">{holds(b.unit)}</span></span>
    </button>
  {/each}
  <!-- Those of the box that is pointed at, once more above the others, as they can run behind them. -->
  {#if at}<svg class="pointer-events-none absolute inset-0 z-10 overflow-visible" {width} height={L.h} aria-hidden="true">{#each drawn as l (l.from + '_' + l.to)}{#if l.from === at || l.to === at}<path d={path(l)} fill="none" stroke="var(--accent)" stroke-width="1.6" stroke-dasharray={l.n ? undefined : '4 4'} marker-end="url(#to-accent)" />{/if}{/each}</svg>{/if}
</div>
<p class="mt-3 text-[13px] leading-relaxed text-mut">
  {#if !lines.length}No recording has a call between these, so nothing is known of who calls whom.
  {:else}Callers are {L.flow ? 'before what they call, from left to right and then down' : 'above what they call'}, as far as recordings show it.{few ? ' Click a line for its calls.' : ` ${count(lines.length, 'line')} are too many to read at once: point at a box to see its own.`} Where there is no line, no recording has a call, which doesn't prove that there is none.{/if}
</p>
