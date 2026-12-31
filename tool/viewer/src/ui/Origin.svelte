<script lang="ts">
  import { named, objectAt } from '../lib/objects';
  import { parts } from '../lib/origins';
  import { viewer } from '../lib/viewer.svelte';
  import OriginChain from './OriginChain.svelte';

  // Where the value of a panel came from, back to its inputs. `at` says which value it is: others can be equal.
  let { at, name, call }: { at: string; name: string; call: number } = $props();
  const M = $derived(viewer.M!), O = $derived(M.T.origin);
  let path = $state('');
  const more = $derived(parts(M, at)), root = $derived(O.of[at + path]);
  const object = $derived(objectAt(M, at));
  const command = $derived(`codetrace origin ${call} ${/^\d+\.o/.test(at) ? 'return' + (M.T.nodes[call].out.length > 1 ? '.' + at.split('.o')[1] : '') : `'${name}'`}${viewer.review?.from() ?? viewer.walk?.from() ?? ''}`);
</script>

<section class="border-t px-4 py-3.5" aria-label="Where it came from">
  <div class="flex flex-wrap items-center gap-x-3 gap-y-1.5">
    <h3 class="text-[13px] font-semibold text-mut">Where it came from</h3>
    <span class="rounded-full border px-2 text-xs text-mut">Experimental</span>
    {#if more.length}
      <label class="ml-auto flex min-w-0 items-center gap-1.5 text-xs text-mut">of
        <select bind:value={path} class="h-7 max-w-52 min-w-0 rounded-md border bg-bg px-1.5 font-mono text-xs text-ink">
          <option value="">the whole</option>
          {#each more as p (p)}<option value={p}>{p}</option>{/each}
        </select>
      </label>
    {/if}
  </div>
  {#if O.why}<p class="mt-2 text-[13px] leading-normal text-mut">{O.why}</p>
  {:else if root === undefined}<p class="mt-2 text-[13px] leading-normal text-mut">{O.cut ? 'This recording has more values than a page can hold the ways of. In a terminal:' : 'Nothing is known about this one. In a terminal:'} <code class="font-mono text-xs wrap-anywhere text-ink">{command}</code></p>
  {:else}
    {#if O.steps[root].d}<p class="mt-2 text-[13px] leading-normal text-mut">This is about the whole. What is in it can have been changed since{more.length ? ', so pick a part to follow that' : ''}.{#if object}{' '}<button class="text-accent underline-offset-3 hover:underline pointer-coarse:py-1" onclick={() => viewer.show({ objects: true, object: object.id })}>What happened to {named(object)}</button>{/if}</p>{/if}
    <div class="mt-2.5">{#key root}<OriginChain {root} />{/key}</div>
    <p class="mt-3 text-xs leading-normal text-mut">Worked out from the recording and the source, so it can still be wrong. Check the lines it names.</p>
  {/if}
</section>
