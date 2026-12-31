<script lang="ts">
  import { atlas } from './lib/atlas.svelte';
  import { chat } from './lib/chat.svelte';
  import { editors } from './lib/editors.svelte';
  import { nav } from './lib/history.svelte';
  import { path } from './lib/path.svelte';
  import { viewer } from './lib/viewer.svelte';
  import { behaviour } from './lib/behaviour';
  import Behaviour from './ui/Behaviour.svelte';
  import Atlas from './ui/Atlas.svelte';
  import Broken from './ui/Broken.svelte';
  import Changes from './ui/Changes.svelte';
  import ChangesBar from './ui/ChangesBar.svelte';
  import CallTree from './ui/CallTree.svelte';
  import Chat from './ui/Chat.svelte';
  import Finding from './ui/Finding.svelte';
  import FindingBar from './ui/FindingBar.svelte';
  import Licences from './ui/Licences.svelte';
  import Outline from './ui/Outline.svelte';
  import Overview from './ui/Overview.svelte';
  import Palette from './ui/Palette.svelte';
  import PathBar from './ui/PathBar.svelte';
  import PathPage from './ui/PathPage.svelte';
  import Pick from './ui/Pick.svelte';
  import Rail from './ui/Rail.svelte';
  import Reader from './ui/Reader.svelte';
  import Resizer from './ui/Resizer.svelte';
  import { shelf } from './lib/shelf.svelte';
  import Shelf from './ui/Shelf.svelte';
  import SidePanel from './ui/SidePanel.svelte';
  import Story from './ui/Story.svelte';
  import Timeline from './ui/Timeline.svelte';
  import TopBar from './ui/TopBar.svelte';

  const night = matchMedia('(prefers-color-scheme: dark)');
  viewer.night = night.matches;
  $effect(() => { const f = () => (viewer.night = night.matches); night.addEventListener('change', f); return () => night.removeEventListener('change', f); });
  $effect.pre(() => { document.documentElement.dataset.theme = viewer.dark ? 'dark' : 'light'; });
  $effect(() => nav.follow());
  $effect(() => { const r = viewer.review; if (r?.closed) document.title = r.R.title; else if (viewer.walk) document.title = viewer.walk.C.title; else if (viewer.M) document.title = viewer.M.T.title; });

  const outline = $derived(viewer.sizes.outline ?? 248), panel = $derived(viewer.sizes.panel ?? (viewer.w > 1200 ? 420 : 360));
  // The chat takes its room from the whole page, which then fits itself into what is left.
  let inner = $state(innerWidth);
  const beside = $derived(chat.on && chat.open && inner >= 900), talk = $derived(Math.max(300, Math.min(viewer.sizes.chat ?? 400, inner - 560)));
  $effect.pre(() => { viewer.w = beside ? inner - talk : inner; });
  $effect.pre(() => { editors.start = chat.on ? chat.edit : null; });
  // The server makes a map or the page of a function when it's asked for, which can take seconds. The browser hardly shows it, so the page does.
  let going = $state(false), soon: ReturnType<typeof setTimeout> | undefined;
  function leaves(e: MouseEvent) {
    const a = (e.target as Element | null)?.closest?.('a'); if (!a || e.defaultPrevented || e.button || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || a.target || a.origin !== location.origin || (a.pathname === location.pathname && a.search === location.search)) return;
    clearTimeout(soon); soon = setTimeout(() => (going = true), 300);
  }
  const stays = () => { clearTimeout(soon); going = false; };
  const aside = $derived(viewer.panel || viewer.valsOn);
</script>

<svelte:window bind:innerWidth={inner} onkeydown={(e) => { if (!atlas && !shelf.list && !behaviour && !chat.key(e)) viewer.key(e); }} onclick={leaves} onpagehide={stays} onpageshow={stays} />

{#if going}<div role="status" class="going fixed inset-x-0 top-0 z-50 h-0.5 overflow-hidden"><span class="sr-only">Opening</span></div>{/if}
<div class="relative flex h-full overflow-hidden">
<div class="flex min-w-0 flex-1 flex-col overflow-hidden">
  {#if atlas}<Atlas />{:else if behaviour}<Behaviour />{:else if shelf.list}<Shelf />{:else if path.first}<PathPage />{:else if viewer.review?.closed}<Overview />{:else if viewer.walk?.closed}<Changes />{:else}
  <TopBar />
  {#if viewer.review}<FindingBar />{:else if path.at >= 0}<PathBar />{:else if viewer.walk}<ChangesBar />{/if}
  <!-- What fails says so: a page that only stops looks frozen. -->
  <svelte:boundary>{#snippet failed(e, again)}<Broken {e} {again} />{/snippet}
  {#if viewer.M}
    <!-- A story goes on over both runs of its finding. All else begins anew with another run. -->
    {#key viewer.M}{#if viewer.view !== 'calls' && viewer.view !== 'finding' && viewer.layout.bars.length > 1}<Timeline />{/if}{/key}
    <div class="relative flex min-h-0 flex-1">
      {#if viewer.view === 'story'}{#key viewer.review?.finding ?? viewer.M}<Story />{/key}{:else}{#key viewer.M}
      {#if viewer.view === 'read' && viewer.w > 1000}
        <div class="relative shrink-0 border-r bg-surface" style:width="{outline}px"><Outline /><Resizer name="outline" size={outline} min={160} max={480} edge="right" label="Width of the call list" /></div>
      {/if}
      {#if viewer.view === 'read'}<Reader />{:else if viewer.view === 'finding'}<Finding />{:else}<CallTree />{/if}
      {/key}{/if}
      {#key viewer.M}
      {#if aside && viewer.w >= 900}
        <div class="relative shrink-0 border-l" style:width="{panel}px"><SidePanel /><Resizer name="panel" size={panel} min={280} max={Math.max(280, viewer.w - 676)} edge="left" label="Width of the panel" /></div>
      {:else if aside}
        <div class="absolute inset-x-0 bottom-0 z-20 h-3/5 border-t bg-bg shadow-pop"><SidePanel /></div>
      {/if}
      {/key}
      {#if viewer.w >= 900}<Rail flat={false} />{/if}
    </div>
    {#if viewer.w < 900}<Rail flat />{/if}
    {#key viewer.M}<Palette />{/key}
  {:else}
    <p class="m-auto max-w-md p-8 text-center text-mut">No trace is open. Record one with <code class="font-mono text-ink">codetrace record</code>, and <code class="font-mono text-ink">codetrace view</code> makes its page.</p>
  {/if}
  </svelte:boundary>
  {/if}
</div>
{#if chat.on && chat.open}
  <div class={beside ? 'relative shrink-0 border-l' : 'absolute inset-0 z-30 bg-bg'} style:width={beside ? talk + 'px' : undefined}><Chat {beside} />{#if beside}<Resizer name="chat" size={talk} min={300} max={Math.max(300, inner - 560)} edge="left" label="Width of the chat" />{/if}</div>
{/if}
{#if viewer.M || viewer.review}<Pick />{/if}
<Licences />
</div>
