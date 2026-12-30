<script lang="ts">
  import ArrowUp from '@lucide/svelte/icons/arrow-up';
  import Plus from '@lucide/svelte/icons/plus';
  import Square from '@lucide/svelte/icons/square';
  import SquarePen from '@lucide/svelte/icons/square-pen';
  import X from '@lucide/svelte/icons/x';
  import { onMount, tick } from 'svelte';
  import { chat } from '../lib/chat.svelte';
  import type { Ctx } from '../lib/context';
  import { enlarge } from '../lib/enlarge.svelte';
  import { viewer } from '../lib/viewer.svelte';
  import Answer from './Answer.svelte';
  import Enlarge from './Enlarge.svelte';

  // Questions about the trace, for an agent on this machine. Where it covers the page it can't be made larger.
  let { beside }: { beside: boolean } = $props();
  let log: HTMLElement | undefined = $state(), field: HTMLTextAreaElement | undefined = $state(), near = chat.y === null;
  onMount(() => { if (log && chat.y !== null) log.scrollTop = chat.y; });
  $effect(() => { chat.input = field ?? null; return () => { chat.input = null; }; });
  const last = $derived(chat.said[chat.said.length - 1]), here = $derived(chat.here()), about = $derived(viewer.review ? 'this review' : 'this trace');
  const lack = $derived(Object.fromEntries(chat.fits.filter((x) => x.lack).map((x) => [x.c.key, x.lack])));
  // Follows the answer, unless the reader scrolled up.
  $effect(() => { void last?.text; void last?.did.length; void last?.error; if (near) void tick().then(() => { if (log) log.scrollTop = log.scrollHeight; }); });
  $effect(() => { void chat.text; if (field) { field.style.height = 'auto'; field.style.height = Math.min(220, field.scrollHeight) + 'px'; } });
  const send = () => { near = true; void chat.send(); };
  const icon = 'grid size-8 shrink-0 place-items-center rounded-md text-mut hover:bg-raised hover:text-ink';
  const nameOf = (id: string) => chat.agents.find((a) => a.id === id)?.name ?? id;
</script>

{#snippet chips(list: Ctx[], lack: Record<string, string>, drop: boolean)}
  <ul class="flex flex-wrap gap-1.5" aria-label="About">
    {#each list as c (c.key)}
      <li class="flex h-6 max-w-full items-center rounded-md border bg-bg text-xs">
        <button class="min-w-0 truncate rounded-md px-2 font-mono hover:text-accent" title="Go to {c.name}" onclick={() => chat.visit(c.go)}>{c.name}</button>
        {#if lack[c.key]}<span class="shrink-0 pr-1.5 {lack[c.key] === 'not sent' ? 'text-warn' : 'text-mut'}" title={lack[c.key] === 'not sent' ? 'Too much was added. Remove something, or ask twice.' : 'Too long to send all of it. The agent is told, and can look up the rest.'}>{lack[c.key]}</span>{/if}
        {#if drop}<button class="grid size-5 shrink-0 place-items-center rounded text-mut hover:bg-raised hover:text-ink" title="Remove" aria-label="Remove {c.name}" onclick={() => chat.drop(c)}><X size={12} aria-hidden="true" /></button>{/if}
      </li>
    {/each}
  </ul>
{/snippet}

<section data-chat aria-label="Chat about {about}" class="flex h-full min-w-0 flex-col bg-bg" {@attach enlarge.pane({ name: 'Chat', inner: true })}>
  <header class="flex h-12 shrink-0 items-center gap-1 border-b pr-1.5 pl-4">
    <h2 class="min-w-0 flex-1 truncate text-sm font-semibold">Ask{chat.agents.length === 1 ? ' ' + chat.agents[0].name : ''}</h2>
    {#if chat.agents.length > 1}<select class="h-8 min-w-0 rounded-md border bg-bg px-2 text-[13px]" aria-label="Agent" value={chat.agent} onchange={(e) => chat.choose(e.currentTarget.value)}>{#each chat.agents as a (a.id)}<option value={a.id}>{a.name}</option>{/each}</select>{/if}
    {#if chat.said.length}<button class={icon} title="New conversation" aria-label="New conversation" onclick={() => chat.reset()}><SquarePen size={15} aria-hidden="true" /></button>{/if}
    {#if beside}<Enlarge class="size-8!" />{/if}
    <button class={icon} title="Close (Esc)" aria-label="Close the chat" onclick={() => chat.hide()}><X size={16} aria-hidden="true" /></button>
  </header>

  <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
  <div bind:this={log} tabindex="0" role="region" aria-label="Conversation" class="min-h-0 flex-1 space-y-5 overflow-y-auto px-4 py-4 -outline-offset-2 in-data-enlarged:px-[max(1rem,calc(50%-22rem))]" onscroll={() => { if (log) { near = log.scrollHeight - log.scrollTop - log.clientHeight < 60; chat.y = near ? null : log.scrollTop; } }}>
    {#if !chat.agents.length}
      <p class="leading-relaxed text-mut">None of the chosen agents was found on this machine. Install Claude Code, or choose another with <code class="font-mono text-ink">codetrace serve -agents</code>.</p>
    {:else if !chat.said.length}
      <div class="space-y-3 text-[13px] leading-relaxed text-mut">
        <p>Select lines by their numbers, or use <span class="text-ink">Ask about</span> on a {viewer.review ? 'finding, call or value' : 'call, value, note or package'}, then ask your question. It runs {chat.who?.name} on this machine.</p>
        <p class={chat.who?.risky ? 'text-warn' : ''}>{chat.who?.limits}</p>
        <p>A question sends the {viewer.review ? 'list of findings' : 'call tree'}, what you added and what the agent reads in <span class="font-mono text-xs wrap-anywhere">{chat.root}</span> to the agent's provider. Nothing is sent before you ask.</p>
        <p>The agent can read secrets in that folder, such as a .env file, also when the trace leaves them out. It keeps the conversation in its own history on this machine.</p>
      </div>
    {/if}
    {#each chat.said as m (m.id)}
      {#if m.fresh}<p class="border-t pt-4 text-[13px] text-mut">New conversation with {nameOf(m.agent)}. It doesn't know what was said above.</p>{/if}
      {#if m.mine}
        <div class="space-y-2 rounded-lg bg-surface px-3 py-2.5">
          <h3 class="sr-only">You</h3>
          {#if m.ctx.length}{@render chips(m.ctx, m.lack, false)}{/if}
          <p class="text-[14px] leading-[1.55] whitespace-pre-wrap wrap-anywhere">{m.text}</p>
        </div>
      {:else}
        {const live = $derived(chat.busy && m === last)}
        <div class="space-y-2.5">
          <h3 class="sr-only">{nameOf(m.agent)}</h3>
          {#if m.changed}<p class="text-[13px] leading-normal text-warn wrap-anywhere">Changed since the recording: {m.changed}. The agent knows, but lines can be off.</p>{/if}
          {#if m.cut}<p class="text-[13px] leading-normal text-warn wrap-anywhere">Too long, so not sent in full: {m.cut}.</p>{/if}
          {#if m.did.length}
            <details class="text-[13px] text-mut"><summary class="cursor-pointer truncate hover:text-ink">{live ? m.did[m.did.length - 1] : m.did.length === 1 ? '1 step' : m.did.length + ' steps'}</summary><ul class="mt-1.5 space-y-0.5 border-l pl-3 font-mono text-xs leading-5">{#each m.did as d}<li class="wrap-anywhere {d.startsWith('not allowed') ? 'text-warn' : ''}">{d}</li>{/each}</ul></details>
          {/if}
          {#if m.text}<Answer text={m.text} at={m.at} />{/if}
          {#if m.error}<p class="text-[13px] leading-normal wrap-anywhere {m.error === 'Stopped.' ? 'text-mut' : 'text-bad'}">{m.error}</p>{/if}
          {#if live}<p class="text-[13px] text-mut"><span class="motion-safe:animate-pulse">{m.text ? 'Working' : 'Thinking'}…</span></p>{/if}
        </div>
      {/if}
    {/each}
  </div>
  <p class="sr-only" aria-live="polite">{chat.busy ? chat.who?.name + ' is working' : last && !last.mine ? (last.error ? 'The answer ended: ' + last.error : 'The answer is complete') : ''}</p>

  {#if chat.agents.length}
    <form class="m-3 mt-0 shrink-0 in-data-enlarged:mx-[max(0.75rem,calc(50%-22.75rem))] rounded-xl border bg-surface p-2 focus-within:border-mut/70" onsubmit={(e) => { e.preventDefault(); send(); }}>
      {#if chat.items.length}<div class="max-h-40 overflow-y-auto px-1 pt-0.5 pb-1.5">{@render chips(chat.items, lack, true)}</div>{/if}
      <textarea bind:this={field} bind:value={chat.text} rows="1" maxlength="20000" aria-label="Your question" placeholder="Ask about {about}" class="block w-full resize-none bg-transparent px-1.5 py-1 text-[14px] leading-normal outline-none placeholder:text-mut"
        onkeydown={(e) => { if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) { e.preventDefault(); send(); } }}></textarea>
      <div class="mt-1 flex items-center gap-2">
        {#if here}<button type="button" class="flex h-7 min-w-0 items-center gap-1.5 rounded-md px-1.5 text-[13px] text-mut hover:bg-raised hover:text-ink" title="Add {here.name} (c)" onclick={() => chat.addHere()}><Plus size={14} class="shrink-0" aria-hidden="true" /><span class="truncate">{here.name}</span></button>{/if}
        <span class="flex-1"></span>
        {#if chat.busy}<button type="button" class="grid size-8 shrink-0 place-items-center rounded-lg border bg-bg hover:bg-raised" title="Stop" aria-label="Stop" onclick={() => chat.stop()}><Square size={13} fill="currentColor" aria-hidden="true" /></button>
        {:else}<button class="grid size-8 shrink-0 place-items-center rounded-lg bg-accent text-accent-ink hover:brightness-110 disabled:cursor-default disabled:bg-raised disabled:text-mut" disabled={!chat.text.trim()} title="Send (Enter)" aria-label="Send"><ArrowUp size={16} aria-hidden="true" /></button>{/if}
      </div>
    </form>
  {/if}
</section>
