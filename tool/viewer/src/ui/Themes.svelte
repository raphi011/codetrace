<script lang="ts">
  import { Monitor, Moon, Sun } from '@lucide/svelte';
  import { viewer, type Theme } from '../lib/viewer.svelte';

  const themes: { id: Theme; name: string; icon: typeof Sun }[] = [{ id: 'system', name: 'System', icon: Monitor }, { id: 'light', name: 'Light', icon: Sun }, { id: 'dark', name: 'Dark', icon: Moon }];
</script>

<div class="flex shrink-0 rounded-md bg-raised p-0.5" role="group" aria-label="Theme">
  {#each themes as t (t.id)}<button class="grid h-7 w-8 place-items-center rounded {viewer.theme === t.id ? 'bg-bg text-ink shadow-sm' : 'text-mut hover:text-ink'}" title={t.name} aria-label={t.name} aria-pressed={viewer.theme === t.id} onclick={() => { viewer.theme = t.id; viewer.keepUi(); }}><t.icon size={14} /></button>{/each}
</div>
