<script lang="ts">
	// The project's memory and how agents use it, live (KnowledgeGraph).
	import { t } from '$lib/i18n';
	import { session } from '$lib/session.svelte';
	import PageHeader from '$lib/app/PageHeader.svelte';
	import KnowledgeGraph from '$lib/app/KnowledgeGraph.svelte';
	import BrainIcon from '@lucide/svelte/icons/brain-circuit';

	let picked = $state('');
	const project = $derived(session.scope || picked || session.project || session.projects[0] || '');
</script>

<div class="flex flex-col gap-4">
	<PageHeader title={t('navKnowledge')} icon={BrainIcon} meta={[project]} subtitle={t('knHelp')}>
		{#snippet actions()}
			{#if !session.scope && session.projects.length > 1}
				<select class="rounded-md border bg-background px-2 py-1 text-sm" value={project} onchange={(e) => (picked = (e.currentTarget as HTMLSelectElement).value)}>
					{#each session.projects as p (p)}<option value={p}>{p}</option>{/each}
				</select>
			{/if}
		{/snippet}
	</PageHeader>
	{#if project}{#key project}<KnowledgeGraph {project} full />{/key}{/if}
</div>
