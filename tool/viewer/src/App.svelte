<script lang="ts">
  import { viewer } from './lib/viewer.svelte';
  import CallTree from './ui/CallTree.svelte';
  import Outline from './ui/Outline.svelte';
  import Palette from './ui/Palette.svelte';
  import Reader from './ui/Reader.svelte';
  import Resizer from './ui/Resizer.svelte';
  import SidePanel from './ui/SidePanel.svelte';
  import Story from './ui/Story.svelte';
  import Timeline from './ui/Timeline.svelte';
  import TopBar from './ui/TopBar.svelte';

  const night = matchMedia('(prefers-color-scheme: dark)');
  viewer.night = night.matches;
  $effect(() => { const f = () => (viewer.night = night.matches); night.addEventListener('change', f); return () => night.removeEventListener('change', f); });
  $effect.pre(() => { document.documentElement.dataset.theme = viewer.dark ? 'dark' : 'light'; });
  $effect(() => { if (viewer.M) document.title = viewer.M.T.title; });

  const outline = $derived(viewer.sizes.outline ?? 248), panel = $derived(viewer.sizes.panel ?? (viewer.w > 1200 ? 420 : 360));
  const aside = $derived(viewer.panel || viewer.valsOn);
</script>

<svelte:window bind:innerWidth={viewer.w} onkeydown={(e) => viewer.key(e)} />

<div class="flex h-full flex-col overflow-hidden">
  <TopBar />
  {#if viewer.error}<p role="alert" class="shrink-0 border-b px-4 py-2 text-bad">{viewer.error}</p>{/if}
  {#if viewer.M}{#key viewer.M}
    {#if viewer.view !== 'calls' && viewer.layout.bars.length > 1}<Timeline />{/if}
    <div class="relative flex min-h-0 flex-1">
      {#if viewer.view === 'read' && viewer.w > 1000}
        <div class="relative shrink-0 border-r bg-surface" style:width="{outline}px"><Outline /><Resizer name="outline" size={outline} min={160} max={480} edge="right" label="Width of the call list" /></div>
      {/if}
      {#if viewer.view === 'read'}<Reader />{:else if viewer.view === 'story'}<Story />{:else}<CallTree />{/if}
      {#if aside && viewer.w >= 900}
        <div class="relative shrink-0 border-l" style:width="{panel}px"><SidePanel /><Resizer name="panel" size={panel} min={280} max={Math.max(280, viewer.w - 640)} edge="left" label="Width of the panel" /></div>
      {:else if aside}
        <div class="absolute inset-x-0 bottom-0 z-20 h-3/5 border-t bg-bg shadow-pop"><SidePanel /></div>
      {/if}
    </div>
    <Palette />
  {/key}{:else}
    <p class="m-auto max-w-md p-8 text-center text-mut">No trace is open. Record one with <code class="font-mono text-ink">codetrace record</code>, then open its JSON file here.</p>
  {/if}
</div>
