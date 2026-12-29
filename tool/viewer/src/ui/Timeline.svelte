<script lang="ts">
  import { untrack } from 'svelte';
  import { ChevronsDownUp, ChevronsUpDown, Maximize, Minus, Plus } from '@lucide/svelte';
  import { enlarge } from '../lib/enlarge.svelte';
  import type { Bar, Model } from '../lib/model';
  import { viewer } from '../lib/viewer.svelte';
  import { failedAt } from '../lib/words';
  import { cut, tidy } from '../lib/values';
  import Bits from './Bits.svelte';
  import Enlarge from './Enlarge.svelte';
  import Resizer from './Resizer.svelte';

  // Every call of the run: events go left to right, depth goes down. It's drawn on a canvas, and only when something changed.
  const ROW = 19, TOP = 8, BOTTOM = 3, SIDE = 16, STRIP = 28, FONT = "500 11px 'IBM Plex Mono', monospace";
  const M = $derived(viewer.M!), L = $derived(viewer.layout), full = $derived(L.to - L.from);
  const content = $derived(TOP + L.rows * ROW + BOTTOM);
  let expanded = $state(false), tall = $state(innerHeight), width = $state(0), high = $state(0);
  // Only whole rows. The story needs the room for itself, so there it has a smaller size of its own.
  const story = $derived(viewer.view === 'story'), size = $derived(story ? 'timeline-story' : 'timeline');
  const snap = (px: number) => TOP + BOTTOM + ROW * Math.max(2, Math.round((px - TOP - BOTTOM) / ROW));
  const most = $derived(snap(tall * 0.6)), usual = $derived((viewer.small ? (story ? 3 : 5) : story ? 5 : 10) * ROW + TOP + BOTTOM);
  let box: HTMLElement = $state()!;
  const big = $derived(!!box && enlarge.el === box);
  const height = $derived(big ? Math.max(TOP + BOTTOM + ROW, high - STRIP - 1) : Math.min(content, expanded ? most : Math.min(most, snap(viewer.sizes[size] ?? usual))));

  let canvas: HTMLCanvasElement;
  // The window in events, and how far it's scrolled down. `now` runs after `goal`.
  type Win = { a: number; b: number; y: number };
  let now: Win = { a: 0, b: 1, y: 0 }, goal: Win = { a: 0, b: 1, y: 0 };
  let shown = $state.raw<Win>({ a: 0, b: 1, y: 0 }), wide = $state(false);
  let frame = 0, last = 0, tip = $state.raw<{ M: Model; i: number; x: number; y: number } | null>(null), dead = false;
  let ink: Record<string, string> = {}, inkOf = '', letter = 6.6;
  const calm = matchMedia('(prefers-reduced-motion: reduce)');

  const room = $derived(Math.max(1, width - 2 * SIDE));
  const xOf = (e: number, w: Win) => SIDE + ((e - w.a) / (w.b - w.a)) * room;
  const eOf = (x: number, w: Win) => w.a + ((x - SIDE) / room) * (w.b - w.a);

  function aim(w: Win, jump = false) {
    const span = Math.min(full, Math.max(Math.min(12, full), w.b - w.a)), a = Math.min(L.to - span, Math.max(L.from, w.a));
    goal = { a, b: a + span, y: Math.min(Math.max(0, content - height), Math.max(0, w.y)) };
    wide = span < full - 0.5;
    if (jump || calm.matches) now = goal;
    draw();
  }
  const zoom = (by: number, x = width / 2) => { const e = eOf(x, goal); const span = Math.min(full, Math.max(12, (goal.b - goal.a) * by)), k = (x - SIDE) / room; aim({ a: e - k * span, b: e + (1 - k) * span, y: goal.y }); };
  const fit = () => aim({ a: L.from, b: L.to, y: goal.y });
  function zoomTo(b: Bar) { const pad = (b.to - b.from) * 0.06; aim({ a: b.from - pad, b: b.to + pad, y: b.row * ROW - height / 3 }); }
  function draw() { if (!frame && !dead) { last = 0; frame = requestAnimationFrame(tick); } }
  function tick(t: number) {
    frame = 0;
    const k = last ? 1 - Math.exp(-(t - last) / 65) : 0.2, far = Math.abs(goal.a - now.a) + Math.abs(goal.b - now.b) > (goal.b - goal.a) / 2000 || Math.abs(goal.y - now.y) > 0.4;
    now = far ? { a: now.a + (goal.a - now.a) * k, b: now.b + (goal.b - now.b) * k, y: now.y + (goal.y - now.y) * k } : goal;
    shown = now; paint();
    if (far) { last = t; frame = requestAnimationFrame(tick); }
  }

  function paint() {
    if (!canvas || !width) return;
    const g = canvas.getContext('2d')!, r = devicePixelRatio || 1, W = Math.round(width * r), H = Math.round(height * r);
    if (canvas.width !== W || canvas.height !== H) { canvas.width = W; canvas.height = H; }
    const theme = document.documentElement.dataset.theme || '';
    if (inkOf !== theme) { inkOf = theme; const s = getComputedStyle(document.documentElement); ink = Object.fromEntries(['bg', 'ink', 'mut', 'accent', 'accent-ink', 'bad', 'warn', 'p0', 'p1', 'p2', 'p3', 'p4', 'p-other'].map((k) => [k, s.getPropertyValue('--' + k).trim()])); }
    g.setTransform(r, 0, 0, r, 0, 0); 
    g.clearRect(0, 0, width, height); g.save(); g.beginPath(); g.rect(0, TOP - 2, width, height - TOP - BOTTOM + 2); g.clip(); // no slivers of the rows above and below
    g.font = FONT; g.textBaseline = 'middle'; letter = g.measureText('m').width;
    const on = new Set(viewer.chain), lit = viewer.lit, faint = theme === 'dark' ? 0.3 : 0.26, h = ROW - 2;
    let cur: Bar | null = null, at: Bar | null = null; const upto: number[] = [], dots: [number, number][] = [];
    for (const b of L.bars) {
      const y = TOP + b.row * ROW - now.y; if (y > height || y + ROW < 0) continue;
      const x = xOf(b.from, now), e = xOf(b.to, now); if (e < 0 || x > width) continue;
      if (b.i === viewer.act) cur = b; if (b.i === viewer.hover) at = b;
      const bad = !!M.T.nodes[b.i].panic || M.failed(b.i), chain = on.has(b.i), dim = lit !== null && M.pkg(b.i) !== lit, strong = lit !== null ? !dim : chain;
      // Slivers next to each other would only pile up on the same pixel.
      if (e - x < 0.7 && !strong && !bad && upto[b.row] !== undefined && x < upto[b.row] + 0.7) continue;
      upto[b.row] = e;
      const w = Math.max(1, e - x - (e - x > 4 ? 1 : 0)), hue = M.hueOf(b.i).slice(6, -1);
      g.fillStyle = ink[bad ? 'bad' : hue]; g.globalAlpha = dim ? 0.07 : strong ? 0.9 : b.i === tip?.i ? faint + 0.2 : bad ? 0.5 : w < 4 ? faint + 0.25 : faint;
      g.beginPath(); g.roundRect(x, y, w, h, w > 8 ? 4 : w > 3 ? 1.5 : 0); g.fill();
      if (bad && !strong && w > 8) { g.fillStyle = ink.bad; g.globalAlpha = dim ? 0.1 : 0.9; g.beginPath(); g.roundRect(x, y, 3, h, [4, 0, 0, 4]); g.fill(); }
      const risk = M.risky(b.i), left = Math.max(x, 0) + 7, space = Math.min(e, width) - left - 6 - (risk ? 9 : 0);
      if (space > letter * 3 && !dim) {
        let t = M.label(b.i); if (t.length * letter > space) t = t.slice(t.indexOf('.') + 1); if (t.length * letter > space && /\w\.\w/.test(t)) t = t.slice(t.indexOf('.') + 1);
        const n = Math.floor(space / letter); if (t.length > n) t = n > 3 ? t.slice(0, n - 1) + '…' : '';
        g.globalAlpha = strong ? 1 : 0.86; g.fillStyle = ink[strong ? 'accent-ink' : 'ink']; if (t) g.fillText(t, left, y + h / 2 + 0.5);
      }
      if (risk && !dim) dots.push([Math.max(x + 3, Math.min(e, width) - 8), y + h / 2]);
    }
    g.globalAlpha = 1;
    for (const [x, y] of dots) { g.beginPath(); g.arc(x, y, 3, 0, 7); g.fillStyle = ink.warn; g.fill(); g.lineWidth = 1.5; g.strokeStyle = ink.bg; g.stroke(); }
    // The call under the pointer, here or in the call list, and the current one.
    for (const [b, c] of [[at, 'ink'], [cur, 'accent']] as [Bar | null, string][]) {
      if (!b || (b === cur && c === 'ink')) continue;
      const x = xOf(b.from, now), w = Math.max(3, xOf(b.to, now) - x - 1), y = TOP + b.row * ROW - now.y;
      g.strokeStyle = ink.bg; g.lineWidth = 4; g.beginPath(); g.roundRect(x - 1, y - 1, w + 2, h + 2, 5); g.stroke();
      g.strokeStyle = ink[c]; g.lineWidth = c === 'ink' ? 1.5 : 2; g.stroke();
    }
    g.restore();
    if (content > height + 1) { const k = height / content; g.fillStyle = ink.mut; g.globalAlpha = 0.45; g.beginPath(); g.roundRect(width - 6, 3 + (now.y / content) * (height - 6), 3, k * (height - 6), 2); g.fill(); g.globalAlpha = 1; }
  }

  // A new trace starts from the whole run. What is hidden doesn't change the window.
  $effect.pre(() => { M; untrack(() => { expanded = false; point(null); aim({ a: L.from, b: L.to, y: 0 }, true); }); });
  // Keep the current call in sight.
  $effect(() => {
    const act = viewer.act, bars = L.bars; width; height;
    untrack(() => {
      const b = bars.find((x) => x.i === act); if (!b || !width) return aim(goal);
      let { a, b: z, y } = goal; const span = z - a;
      if (b.to < a + span * 0.02 || b.from > z - span * 0.02) { a = Math.min(b.from - span * 0.2, b.to); z = a + span; }
      const top = b.row * ROW, view = height - TOP - BOTTOM;
      if (top < y + ROW) y = top - ROW; else if (top + ROW > y + view) y = top + ROW * 2 - view;
      aim({ a, b: z, y });
    });
  });
  $effect(() => { viewer.act; viewer.lit; viewer.hover; viewer.dark; L; width; height; tip; draw(); });
  $effect(() => () => { dead = true; cancelAnimationFrame(frame); viewer.hover = -1; viewer.lit = null; });
  $effect(() => { document.fonts?.ready.then(draw); });

  function under(e: { clientX: number; clientY: number }): Bar | null {
    const r = canvas.getBoundingClientRect(), x = e.clientX - r.left, row = Math.floor((e.clientY - r.top - TOP + now.y) / ROW);
    let best: Bar | null = null, by = 5;
    for (const b of L.bars) if (b.row === row) { const l = xOf(b.from, now), z = xOf(b.to, now), off = x < l ? l - x : x > z ? x - z : 0; if (off < by) { by = off; best = b; } if (!off) break; }
    return best;
  }
  let drag: { x: number; y: number; w: Win; moved: boolean } | null = null, dragging = $state(false);
  const down = (e: PointerEvent) => { if (e.button) return; drag = { x: e.clientX, y: e.clientY, w: goal, moved: false }; canvas.setPointerCapture(e.pointerId); };
  function move(e: PointerEvent) {
    if (drag) {
      const dx = e.clientX - drag.x, dy = e.clientY - drag.y;
      if (!drag.moved && Math.hypot(dx, dy) < 4) return;
      drag.moved = dragging = true; point(null); const k = (dx / room) * (drag.w.b - drag.w.a);
      return aim({ a: drag.w.a - k, b: drag.w.b - k, y: drag.w.y - dy }, true);
    }
    point(e);
  }
  function point(e: PointerEvent | null) {
    const b = e && e.pointerType !== 'touch' ? under(e) : null; viewer.hover = b ? b.i : -1;
    if (!b || !e) { if (tip) tip = null; return; }
    const r = box.getBoundingClientRect(); tip = { M, i: b.i, x: e.clientX - r.left, y: e.clientY - r.top };
  }
  function up(e: PointerEvent) { const click = drag && !drag.moved; drag = null; dragging = false; if (click) { const b = under(e); if (b) viewer.go(b.i); } }
  $effect(() => {
    const f = (e: WheelEvent) => {
      e.preventDefault(); point(null); const unit = e.deltaMode ? 16 : 1, dx = (e.shiftKey ? e.deltaX || e.deltaY : e.deltaX) * unit, dy = e.deltaY * unit;
      if (e.altKey) return aim({ ...goal, y: goal.y + dy });
      if (e.shiftKey || Math.abs(dx) > Math.abs(dy)) { const k = (dx / room) * (goal.b - goal.a); return aim({ ...goal, a: goal.a + k, b: goal.b + k }); }
      zoom(Math.exp(Math.max(-120, Math.min(120, dy)) * (e.ctrlKey ? 0.01 : 0.0022)), e.clientX - canvas.getBoundingClientRect().left);
    };
    canvas.addEventListener('wheel', f, { passive: false }); return () => canvas.removeEventListener('wheel', f);
  });
  function scrub(e: PointerEvent) {
    if (!(e.buttons & 1)) return; const el = e.currentTarget as HTMLElement, r = el.getBoundingClientRect(), span = goal.b - goal.a, mid = L.from + ((e.clientX - r.left) / r.width) * full;
    if (e.type === 'pointerdown') el.setPointerCapture(e.pointerId); aim({ a: mid - span / 2, b: mid + span / 2, y: goal.y });
  }
  // Not `disabled`, which would drop the focus of whoever just pressed it.
  const tool = 'grid size-6 place-items-center rounded text-mut hover:bg-raised hover:text-ink aria-disabled:cursor-default aria-disabled:opacity-35 aria-disabled:hover:bg-transparent aria-disabled:hover:text-mut';
</script>

<svelte:window bind:innerHeight={tall} />

<section aria-label="Timeline of the calls" class="relative shrink-0 border-b bg-surface" style:height="{height + STRIP + 1}px" bind:this={box} bind:clientWidth={width} bind:clientHeight={high} {@attach enlarge.pane({ name: 'Timeline of the calls' })}>
  <!-- The call list and the call tree offer the same to a keyboard. -->
  <canvas
    bind:this={canvas} aria-hidden="true" class="block touch-none select-none {dragging ? 'cursor-grabbing' : tip ? 'cursor-pointer' : 'cursor-grab'}" style:width="{width}px" style:height="{height}px"
    onpointerdown={down} onpointermove={move} onpointerup={up} onpointercancel={() => { drag = null; dragging = false; }} onpointerleave={() => point(null)}
    ondblclick={(e) => { const b = under(e); if (b) zoomTo(b); }}
  ></canvas>

  <!-- A strip of its own, so nothing covers the bars. -->
  <div class="flex items-center gap-3 pr-2.5 pl-4" style:height="{STRIP}px">
    {#if wide}
      <div class="relative h-1.5 min-w-0 flex-1 cursor-pointer touch-none rounded-full bg-ink/8" aria-hidden="true" title="The part of the run in view" onpointerdown={scrub} onpointermove={scrub}>
        <span class="absolute inset-y-0 min-w-2 rounded-full bg-accent/70" style:left="{((shown.a - L.from) / full) * 100}%" style:width="{((shown.b - shown.a) / full) * 100}%"></span>
      </div>
    {:else}
      <p class="min-w-0 flex-1 truncate text-xs text-mut" title="Calls run left to right in the order their events were recorded. Widths count events, not time. Scroll to zoom, drag to move, double-click a call to zoom to it.">In the order of events, not to scale in time</p>
    {/if}
    <div class="flex shrink-0 items-center" role="group" aria-label="Zoom the timeline">
      {#if !viewer.small}
        <button class={tool} title="Zoom out" aria-label="Zoom out" aria-disabled={!wide} onclick={() => wide && zoom(1.8)}><Minus size={14} /></button>
        <button class={tool} title="Zoom in" aria-label="Zoom in" onclick={() => { const b = L.bars.find((x) => x.i === viewer.act), x = b ? (xOf(b.from, goal) + xOf(b.to, goal)) / 2 : width / 2; zoom(1 / 1.8, Math.min(width - SIDE, Math.max(SIDE, x))); }}><Plus size={14} /></button>
        <button class={tool} title="Fit the whole run" aria-label="Fit the whole run" aria-disabled={!wide} onclick={() => wide && fit()}><Maximize size={13} /></button>
      {/if}
      {#if !big && (content > height + 1 || expanded)}
        <button class={tool} title={expanded ? 'Make the timeline smaller' : 'Show more rows'} aria-label={expanded ? 'Make the timeline smaller' : 'Show more rows'} aria-pressed={expanded} onclick={() => (expanded = !expanded)}>{#if expanded}<ChevronsDownUp size={14} />{:else}<ChevronsUpDown size={14} />{/if}</button>
      {/if}
      <Enlarge class="size-6!" />
    </div>
  </div>

  {#if tip}
    {const n = $derived(tip.M.T.nodes[tip.i])}{const args = $derived(tip.M.args(tip.i, 80))}{const out = $derived(tip.M.outs(tip.i, 120))}
    <div class="pointer-events-none absolute z-30 w-max max-w-sm rounded-lg border bg-bg px-3 py-2 text-xs shadow-pop" style:left="{Math.max(8, Math.min(tip.x + 14, width - 392))}px" style:top="{tip.y + 18}px">
      <div class="flex items-center gap-2 font-mono text-[13px] font-semibold wrap-anywhere"><span class="size-2 shrink-0 rounded-full" style:background={tip.M.hueOf(tip.i)}></span>{tip.M.label(tip.i)}</div>
      {#if args}<div class="mt-1 line-clamp-3 font-mono wrap-anywhere"><Bits text={args} /></div>{/if}
      {#if n.panic}<div class="mt-1 font-medium text-bad">{failedAt(tip.M, tip.i)}</div>{#if n.threw}<div class="mt-1 line-clamp-2 font-mono wrap-anywhere"><Bits text={cut(tidy(n.threw), 120)} /></div>{/if}{:else if out}<div class="mt-1 line-clamp-2 font-mono wrap-anywhere {tip.M.failed(tip.i) ? 'text-bad' : ''}"><span class="mr-1.5 text-mut">→</span><Bits text={out} /></div>{/if}
      {#if tip.M.risky(tip.i)}<div class="mt-1 font-medium text-warn">Possible problem noted</div>{/if}
    </div>
  {/if}
  {#if !expanded && !big}<Resizer name={size} size={height} min={TOP + BOTTOM + 2 * ROW} max={Math.min(content, most)} edge="bottom" label="Height of the timeline" />{/if}
</section>
