<script lang="ts">
	// The project's memory and how agents use it, live (the Knowledge page, and
	// an item's Knowledge tab with only what that item's steps consulted). The graph links the
	// notes (.barnraise/memories) to the files they concern, notes learned by
	// the same items to each other, and every recent retrieval from its item
	// through the files the code graph reached to the notes it gave, coloured
	// by the agents' verdicts. Each retrieval also reads as a tree, depth by
	// depth: the item's files, the files they reach, the notes, the notes
	// linked to those. Useful notes rise, unhelpful ones and the paths that
	// led to them sink, and notes nobody needs retire by themselves.
	import { onDestroy } from 'svelte';
	import { Badge } from '$lib/components/ui/badge';
	import { Button } from '$lib/components/ui/button';
	import { t } from '$lib/i18n';
	import { ago } from '$lib/format';
	import { session } from '$lib/session.svelte';
	import { href } from '$lib/router.svelte';
	import { knowledge, restoreNote, type KnowledgeView, type KnowledgeNote, type Retrieval, type NoteHit } from '$lib/rest';
	import { layout, type GNode, type GLink } from '$lib/app/forcegraph';
	import Section from '$lib/app/Section.svelte';
	import Empty from '$lib/app/Empty.svelte';
	import FileIcon from '@lucide/svelte/icons/file-code-2';
	import ShareIcon from '@lucide/svelte/icons/share-2';
	import NoteIcon from '@lucide/svelte/icons/sticky-note';
	import TagIcon from '@lucide/svelte/icons/tag';
	import CheckIcon from '@lucide/svelte/icons/circle-check';
	import XIcon from '@lucide/svelte/icons/circle-x';
	import MinusIcon from '@lucide/svelte/icons/circle-dashed';

	let { project, item = '', full = false }: { project: string; item?: string; full?: boolean } = $props();
	let view = $state<KnowledgeView | null>(null);
	let error = $state('');
	let fresh = $state(''); // the retrieval that just arrived, highlighted for a while
	let freshTimer: ReturnType<typeof setTimeout> | undefined;
	let lastTop = '';
	let alive = true;

	async function load() {
		if (!project) return;
		try {
			const v = await knowledge(project, item);
			if (!alive) return;
			const top = v.retrievals[0]?.id || '';
			if (lastTop && top && top !== lastTop) {
				fresh = top;
				clearTimeout(freshTimer);
				freshTimer = setTimeout(() => (fresh = ''), 8000);
			}
			lastTop = top;
			view = v;
			error = '';
		} catch (e) {
			error = e instanceof Error ? e.message : String(e);
		}
	}
	let poll: ReturnType<typeof setInterval> | undefined;
	$effect(() => {
		void project;
		void item;
		lastTop = '';
		load();
		clearInterval(poll);
		poll = setInterval(load, 30000);
	});
	// Live: a knowledge event (a retrieval, a rating, a retirement) reads again.
	$effect(() => {
		void session.tick;
		const ch = session.changes;
		if (ch === null || ch.some((c) => c.type.startsWith('knowledge.') && (!c.project || c.project === project))) load();
	});
	onDestroy(() => {
		alive = false;
		clearInterval(poll);
		clearTimeout(freshTimer);
	});

	const reachedIds = $derived(new Set((view?.retrievals ?? []).flatMap((r) => r.hits.flatMap((h) => h.path.filter((s) => s.startsWith('note:')).map((s) => s.slice(5))))));
	const notes = $derived(full ? (view?.notes ?? []) : (view?.notes ?? []).filter((n) => reachedIds.has(n.id)));
	const retrievals = $derived(view?.retrievals ?? []);
	const byNote = $derived(new Map(notes.map((n) => [n.id, n])));
	const active = $derived(notes.filter((n) => n.status === 'active').length);
	const rated = $derived(notes.reduce((s, n) => s + n.useful + n.unhelpful, 0));
	const usefulRate = $derived(rated ? Math.round((100 * notes.reduce((s, n) => s + n.useful, 0)) / rated) : 0);

	// ---- the graph -------------------------------------------------------
	type Kind = 'note' | 'file' | 'item' | 'area';
	type VNode = GNode & { kind: Kind; label: string; note?: KnowledgeNote; status?: string; net?: number };
	type VLink = GLink & { kind: 'about' | 'learned' | 'path'; tone?: 'useful' | 'unhelpful' | 'given' | 'considered'; fresh?: boolean };

	let width = $state(800);
	const height = 520;
	let selected = $state<string>('');
	let hover = $state<string>('');
	let onlyRecent = $state(12);

	const stepId = (step: string) => {
		const i = step.indexOf(':');
		const kind = step.slice(0, i);
		const name = step.slice(i + 1);
		if (kind === 'neighbor' || kind === 'file') return 'file:' + name;
		return kind + ':' + name;
	};
	const toneOf = (h: NoteHit): VLink['tone'] => (h.rating === 'useful' ? 'useful' : h.rating === 'wrong' ? 'unhelpful' : h.rating === 'unhelpful' ? 'considered' : h.picked ? 'given' : 'considered');

	const graph = $derived.by(() => {
		const nodes = new Map<string, VNode>();
		const links = new Map<string, VLink>();
		const add = (n: VNode) => {
			if (!nodes.has(n.id)) nodes.set(n.id, n);
			return nodes.get(n.id)!;
		};
		const link = (l: VLink) => {
			const key = l.source + '>' + l.target + '>' + l.kind;
			const cur = links.get(key);
			// The strongest verdict wins on a shared path.
			const rank = { useful: 4, unhelpful: 3, given: 2, considered: 1, undefined: 0 } as Record<string, number>;
			if (!cur || rank[String(l.tone)] > rank[String(cur.tone)] || l.fresh) links.set(key, { ...cur, ...l, fresh: l.fresh || cur?.fresh });
		};
		for (const n of notes) {
			add({ id: 'note:' + n.id, kind: 'note', label: n.id, note: n, status: n.status, net: n.useful - n.unhelpful, r: 7 + Math.min(9, Math.sqrt(n.picked) * 2.2) });
			for (const f of n.files ?? []) {
				add({ id: 'file:' + f, kind: 'file', label: f, r: 4 });
				link({ source: 'note:' + n.id, target: 'file:' + f, kind: 'about', length: 50 });
			}
			for (const a of n.areas ?? []) {
				add({ id: 'area:' + a, kind: 'area', label: a, r: 5 });
				link({ source: 'note:' + n.id, target: 'area:' + a, kind: 'about', length: 60, strength: 0.5 });
			}
		}
		for (let i = 0; i < notes.length; i++)
			for (let j = i + 1; j < notes.length; j++)
				if ((notes[i].sources ?? []).some((s) => (notes[j].sources ?? []).includes(s)))
					link({ source: 'note:' + notes[i].id, target: 'note:' + notes[j].id, kind: 'learned', length: 90, strength: 0.3 });
		for (const r of retrievals.slice(0, onlyRecent)) {
			const item = add({ id: 'item:' + r.item_id, kind: 'item', label: r.item_id, r: 6 });
			for (const h of r.hits) {
				let prev = item.id;
				for (const step of h.path) {
					const id = stepId(step);
					const kind = id.slice(0, id.indexOf(':')) as Kind;
					if (!nodes.has(id)) add({ id, kind, label: id.slice(id.indexOf(':') + 1), r: kind === 'note' ? 7 : 4, note: kind === 'note' ? byNote.get(id.slice(5)) : undefined });
					link({ source: prev, target: id, kind: 'path', tone: toneOf(h), fresh: r.id === fresh, length: 60 });
					prev = id;
				}
			}
		}
		const ns = [...nodes.values()];
		const ls = [...links.values()];
		layout(ns, ls, Math.max(320, width), height);
		return { nodes: ns, links: ls, byId: new Map(ns.map((n) => [n.id, n])) };
	});
	const neighbours = $derived.by(() => {
		const focus = hover || selected;
		const set = new Set<string>();
		if (!focus) return set;
		set.add(focus);
		for (const l of graph.links) {
			if (l.source === focus) set.add(l.target);
			if (l.target === focus) set.add(l.source);
		}
		return set;
	});
	const nodeFill = (n: VNode) => {
		switch (n.kind) {
			case 'file':
				return 'fill-amber-500';
			case 'item':
				return 'fill-violet-500';
			case 'area':
				return 'fill-teal-500';
		}
		if (n.status && n.status !== 'active') return 'fill-muted-foreground/40';
		return (n.net ?? 0) > 0 ? 'fill-emerald-500' : (n.net ?? 0) < 0 ? 'fill-rose-500' : 'fill-sky-500';
	};
	const linkStroke = (l: VLink) => {
		if (l.kind === 'learned') return 'stroke-violet-400/60';
		if (l.kind === 'about') return 'stroke-border';
		switch (l.tone) {
			case 'useful':
				return 'stroke-emerald-500';
			case 'unhelpful':
				return 'stroke-rose-500';
			case 'given':
				return 'stroke-amber-500';
		}
		return 'stroke-muted-foreground/25';
	};
	const sel = $derived(selected ? graph.byId.get(selected) : undefined);

	// ---- the depth view of a retrieval -----------------------------------
	type TNode = { key: string; kind: string; name: string; children: TNode[]; hit?: NoteHit };
	function tree(r: Retrieval): TNode[] {
		const roots: TNode[] = [];
		for (const h of r.hits) {
			let level = roots;
			h.path.forEach((step, i) => {
				const at = step.indexOf(':');
				const kind = step.slice(0, at);
				const name = step.slice(at + 1);
				const last = i === h.path.length - 1;
				let n = level.find((x) => x.key === step && (!last || !x.hit));
				if (!n) {
					n = { key: step, kind, name, children: [] };
					level.push(n);
				}
				if (last) n.hit = h;
				level = n.children;
			});
		}
		return roots;
	}
	let open = $state<Record<string, boolean>>({});
	const shown = $derived(
		retrievals.filter((r) => !sel || (sel.kind === 'item' ? 'item:' + r.item_id === sel.id : r.hits.some((h) => h.path.some((s) => stepId(s) === sel.id))))
	);
	const notesOf = (id: string) => notes.filter((n) => (n.files ?? []).some((f) => 'file:' + f === id) || (n.areas ?? []).some((a) => 'area:' + a === id));
</script>

<div class="flex flex-col gap-4">

	{#if full}
	<div class="grid grid-cols-2 gap-3 sm:grid-cols-4">
		{#each [[t('knActive'), active], [t('knRetired'), notes.length - active], [t('knRetrievals'), retrievals.length], [t('knUseful'), rated ? usefulRate + '%' : '–']] as [label, value] (label)}
			<div class="rounded-lg border bg-card px-4 py-3">
				<div class="text-xs text-muted-foreground">{label}</div>
				<div class="num text-2xl font-semibold">{value}</div>
			</div>
		{/each}
	</div>
	{/if}

	{#if error}<div class="px-1"><Empty text={error} /></div>{/if}

	<Section title={t('knGraph')} sub={t('knGraphHelp')} pad={false}>
		{#snippet right()}
			<label class="flex items-center gap-2 text-xs text-muted-foreground">
				{t('knRecent')}
				<select class="rounded border bg-background px-1 py-0.5" bind:value={onlyRecent}>
					{#each [0, 5, 12, 30, 60] as n (n)}<option value={n}>{n}</option>{/each}
				</select>
			</label>
		{/snippet}
		<div class="grid gap-0 lg:grid-cols-[1fr_320px]">
			<div class="relative min-w-0 border-b lg:border-r lg:border-b-0" bind:clientWidth={width}>
				{#if !notes.length && !retrievals.length}
					<div class="px-4 py-3"><Empty text={item ? t('knItemEmpty') : t('knEmpty')} /></div>
				{:else}
					<svg viewBox="0 0 {Math.max(320, width)} {height}" class="block h-[520px] w-full select-none" role="img" aria-label={t('knGraph')}>
						{#each graph.links as l (l.source + l.target + l.kind)}
							{@const a = graph.byId.get(l.source)}
							{@const b = graph.byId.get(l.target)}
							{#if a && b}
								<line x1={a.x} y1={a.y} x2={b.x} y2={b.y}
									class="{linkStroke(l)} {l.fresh ? 'kn-flow' : ''} transition-opacity"
									stroke-width={l.kind === 'path' ? (l.tone === 'considered' ? 1 : 2) : 1}
									stroke-dasharray={l.kind === 'learned' ? '4 4' : l.fresh ? '6 6' : undefined}
									opacity={neighbours.size && !(neighbours.has(l.source) && neighbours.has(l.target)) ? 0.12 : 1} />
							{/if}
						{/each}
						{#each graph.nodes as n (n.id)}
							<g transform="translate({n.x},{n.y})" class="cursor-pointer" opacity={neighbours.size && !neighbours.has(n.id) ? 0.25 : 1}
								role="button" tabindex="0" aria-label={n.label}
								onmouseenter={() => (hover = n.id)} onmouseleave={() => (hover = '')}
								onclick={() => (selected = selected === n.id ? '' : n.id)}
								onkeydown={(e) => e.key === 'Enter' && (selected = selected === n.id ? '' : n.id)}>
								{#if n.kind === 'file'}
									<rect x={-n.r} y={-n.r} width={n.r * 2} height={n.r * 2} rx="1.5" class={nodeFill(n)} />
								{:else}
									<circle r={n.r} class="{nodeFill(n)} {selected === n.id ? 'stroke-foreground' : 'stroke-background'}" stroke-width="2" />
								{/if}
								{#if n.kind !== 'file' || neighbours.has(n.id)}
									<text y={-n.r - 4} text-anchor="middle" class="fill-foreground text-[10px] {n.kind === 'note' ? 'font-semibold' : ''}">{n.kind === 'file' ? n.label.split('/').pop() : n.label}</text>
								{/if}
							</g>
						{/each}
					</svg>
					<div class="flex flex-wrap gap-x-4 gap-y-1 border-t px-4 py-2 text-[11px] text-muted-foreground">
						<span><span class="mr-1 inline-block size-2 rounded-full bg-emerald-500"></span>{t('knLegendUseful')}</span>
						<span><span class="mr-1 inline-block size-2 rounded-full bg-sky-500"></span>{t('knLegendUnrated')}</span>
						<span><span class="mr-1 inline-block size-2 rounded-full bg-rose-500"></span>{t('knLegendUnhelpful')}</span>
						<span><span class="mr-1 inline-block size-2 rounded-sm bg-amber-500"></span>{t('knLegendFile')}</span>
						<span><span class="mr-1 inline-block size-2 rounded-full bg-violet-500"></span>{t('knLegendItem')}</span>
						<span><span class="mr-1 inline-block h-px w-4 border-t border-dashed border-violet-400 align-middle"></span>{t('knLegendLearned')}</span>
					</div>
				{/if}
			</div>
			<aside class="min-w-0 p-4 text-sm">
				{#if !sel}
					<p class="text-muted-foreground">{t('knPick')}</p>
				{:else if sel.kind === 'note' && sel.note}
					{@const n = sel.note}
					<div class="flex items-center gap-2"><NoteIcon class="size-4 text-muted-foreground" /><span class="num text-muted-foreground">{n.id}</span>
						<Badge variant="outline">{t('knStatus_' + n.status)}</Badge></div>
					<h3 class="mt-1 font-semibold">{n.title}</h3>
					<p class="mt-2 whitespace-pre-line text-muted-foreground">{n.body}</p>
					<dl class="mt-3 grid grid-cols-2 gap-x-3 gap-y-1 text-xs">
						<dt class="text-muted-foreground">{t('knGiven')}</dt><dd class="num">{n.picked} / {n.considered}</dd>
						<dt class="text-muted-foreground">{t('knVerdicts')}</dt><dd class="num"><span class="text-emerald-600">+{n.useful}</span> <span class="text-rose-600">−{n.unhelpful}</span></dd>
						<dt class="text-muted-foreground">{t('knConfirmed')}</dt><dd class="num">{n.confirmed}</dd>
						{#if n.last_picked}<dt class="text-muted-foreground">{t('knLastGiven')}</dt><dd>{ago(n.last_picked)}</dd>{/if}
					</dl>
					{#if n.retired_why}<p class="mt-2 text-xs text-st-needs">{n.retired_why}</p>{/if}
					{#if n.status !== 'active'}
						<Button size="sm" variant="outline" class="mt-2" onclick={async () => { await restoreNote(project, n.id); load(); }}>{t('knRestore')}</Button>
					{/if}
					{#if n.picked >= 4 && n.useful * 3 < n.picked}
						<p class="mt-3 rounded-md border border-st-needs/40 bg-st-needs/5 p-2 text-xs">{t('knDiagMuchLittle', n.picked, n.useful)}</p>
					{/if}
					{#if n.steps && Object.keys(n.steps).length}
						<div class="mt-3 text-xs font-medium">{t('knBySteps')}</div>
						<ul class="mt-1 space-y-0.5 text-xs">
							{#each Object.entries(n.steps) as [step, u] (step)}
								<li class="flex justify-between gap-2">
									<span>{step}{#if u.muted} · <span class="text-st-needs">{t('knMuted')}</span>{/if}</span>
									<span class="num"><span class="text-emerald-600">+{u.useful}</span> <span class="text-muted-foreground">·{u.not_needed}</span>{#if u.wrong} <span class="text-rose-600">✗{u.wrong}</span>{/if}</span>
								</li>
							{/each}
						</ul>
					{/if}
					{#if n.reasons?.length}
						<div class="mt-3 text-xs font-medium">{t('knReasons')}</div>
						<ul class="mt-1 list-disc space-y-0.5 pl-4 text-xs text-muted-foreground">
							{#each n.reasons.slice().reverse() as r, i (i)}<li>{r}</li>{/each}
						</ul>
					{/if}
					{#if n.paths && Object.keys(n.paths).length}
						<div class="mt-3 text-xs font-medium">{t('knPaths')}</div>
						<ul class="mt-1 space-y-0.5 text-xs">
							{#each Object.entries(n.paths).sort((a, b) => b[1] - a[1]) as [p, v] (p)}
								<li class="flex justify-between gap-2"><code class="truncate">{p}</code><span class="num {v > 0 ? 'text-emerald-600' : v < 0 ? 'text-rose-600' : ''}">{v > 0 ? '+' : ''}{v}</span></li>
							{/each}
						</ul>
					{/if}
					<div class="mt-3 text-xs text-muted-foreground"><code>{n.path}</code></div>
					{#if n.sources?.length}<div class="mt-1 text-xs text-muted-foreground">{t('knLearnedBy')} {#each n.sources as s, i (s)}{i ? ', ' : ''}<a class="num hover:underline" href={href('item', project, s)}>{s}</a>{/each}</div>{/if}
				{:else}
					<div class="flex items-center gap-2 font-semibold">
						{#if sel.kind === 'file'}<FileIcon class="size-4" />{:else if sel.kind === 'area'}<TagIcon class="size-4" />{:else}<ShareIcon class="size-4" />{/if}
						{#if sel.kind === 'item'}<a class="hover:underline" href={href('item', project, sel.label)}>{sel.label}</a>{:else}<code class="break-all">{sel.label}</code>{/if}
					</div>
					{#if sel.kind !== 'item'}
						{@const list = notesOf(sel.id)}
						<div class="mt-2 text-xs text-muted-foreground">{t('knNotesHere', list.length)}</div>
						<ul class="mt-1 space-y-1">
							{#each list as n (n.id)}<li><button class="text-left hover:underline" onclick={() => (selected = 'note:' + n.id)}><span class="num text-muted-foreground">{n.id}</span> {n.title}</button></li>{/each}
						</ul>
					{/if}
					<div class="mt-2 text-xs text-muted-foreground">{t('knRetrievalsHere', shown.length)}</div>
				{/if}
			</aside>
		</div>
	</Section>

	<Section title={t('knLive')} count={shown.length} sub={sel ? t('knLiveFiltered', sel.label) : t('knLiveHelp')} pad={false}>
		{#snippet right()}{#if sel}<Button size="sm" variant="ghost" onclick={() => (selected = '')}>{t('knClear')}</Button>{/if}{/snippet}
		{#if !shown.length}<div class="px-4 py-3"><Empty text={t('knNoRetrievals')} /></div>{:else}
			<ul class="divide-y">
				{#each shown.slice(0, 40) as r (r.id)}
					{@const given = r.hits.filter((h) => h.picked)}
					<li class="px-4 py-2.5 text-sm {r.id === fresh ? 'kn-fresh' : ''}">
						<button class="flex w-full flex-wrap items-center gap-x-3 gap-y-1 text-left" onclick={() => (open = { ...open, [r.id]: !open[r.id] })}>
							<span class="text-muted-foreground">{open[r.id] ? '▾' : '▸'}</span>
							<a class="num font-medium hover:underline" href={href('item', project, r.item_id)} onclick={(e) => e.stopPropagation()}>{r.item_id}</a>
							<span class="text-xs text-muted-foreground">{r.agent} · {r.step} · {ago(r.at)}</span>
							<span class="ml-auto flex items-center gap-1.5 text-xs">
								<Badge variant="outline">{t('knGivenN', given.length)}</Badge>
								<span class="text-muted-foreground">{t('knConsideredN', r.hits.length)}</span>
								{#each given as h (h.id)}
									{#if h.rating === 'useful'}<CheckIcon class="size-3.5 text-emerald-500" />{:else if h.rating === 'wrong'}<XIcon class="size-3.5 text-rose-500" />{:else if h.rating === 'unhelpful'}<XIcon class="size-3.5 text-muted-foreground" />{:else}<MinusIcon class="size-3.5 text-muted-foreground" />{/if}
								{/each}
							</span>
						</button>
						{#if open[r.id]}
							<div class="mt-2 rounded-md border bg-muted/30 p-3 font-mono text-xs">
								<div class="font-semibold">{r.item_id}</div>
								{@render branch(tree(r), 1)}
							</div>
						{/if}
					</li>
				{/each}
			</ul>
		{/if}
	</Section>

	{#if full}
	<Section title={t('knNotes')} count={notes.length} sub={t('knNotesHelp')} pad={false}>
		{#if !notes.length}<div class="px-4 py-3"><Empty text={t('knEmpty')} /></div>{:else}
			<div class="overflow-x-auto">
				<table class="w-full text-sm">
					<thead class="text-left text-xs text-muted-foreground">
						<tr><th class="px-4 py-2">{t('knNote')}</th><th class="px-2">{t('knStatus')}</th><th class="px-2 text-right">{t('knGiven')}</th><th class="px-2 text-right">{t('knVerdicts')}</th><th class="px-4 text-right">{t('knLastGiven')}</th></tr>
					</thead>
					<tbody class="divide-y">
						{#each [...notes].sort((a, b) => b.useful - b.unhelpful - (a.useful - a.unhelpful) || b.picked - a.picked) as n (n.id)}
							<tr class="cursor-pointer hover:bg-muted/40 {n.status !== 'active' ? 'opacity-60' : ''}" onclick={() => (selected = 'note:' + n.id)}>
								<td class="px-4 py-2"><span class="num text-muted-foreground">{n.id}</span> {n.title}</td>
								<td class="px-2 text-xs">{t('knStatus_' + n.status)}{#if n.retired_why} · {n.retired_why}{/if}</td>
								<td class="num px-2 text-right">{n.picked}</td>
								<td class="num px-2 text-right"><span class="text-emerald-600">+{n.useful}</span> <span class="text-rose-600">−{n.unhelpful}</span></td>
								<td class="px-4 text-right text-xs text-muted-foreground">{n.last_picked ? ago(n.last_picked) : '–'}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</Section>
	{/if}
</div>

{#snippet branch(nodes: TNode[], depth: number)}
	{#each nodes as n (n.key + (n.hit?.id || ''))}
		<div class="flex items-center gap-2 py-0.5" style="padding-left: {depth * 16}px">
			<span class="text-muted-foreground">└</span>
			{#if n.kind === 'note'}
				<NoteIcon class="size-3.5 {n.hit?.picked ? 'text-sky-500' : 'text-muted-foreground'}" />
				<button class="hover:underline {n.hit?.picked ? 'font-semibold' : 'text-muted-foreground'}" onclick={() => (selected = 'note:' + n.name)}>{n.name}</button>
				<span class="truncate text-muted-foreground">{byNote.get(n.name)?.title ?? n.hit?.title ?? ''}</span>
				{#if n.hit}
					<span class="ml-auto flex shrink-0 items-center gap-2">
						<span class="text-muted-foreground" title="graph · lexical · linked">{n.hit.score.toFixed(2)}</span>
						{#if n.hit.picked}<Badge variant="outline">{t('knGivenBadge')}</Badge>{:else}<span class="text-muted-foreground">{t('knCut')}</span>{/if}
						{#if n.hit.rating === 'useful'}<CheckIcon class="size-3.5 text-emerald-500" />{:else if n.hit.rating === 'wrong'}<XIcon class="size-3.5 text-rose-500" />{:else if n.hit.rating === 'unhelpful'}<XIcon class="size-3.5 text-muted-foreground" />{:else if n.hit.picked}<MinusIcon class="size-3.5 text-muted-foreground" />{/if}
					</span>
				{/if}
			{:else}
				{#if n.kind === 'area'}<TagIcon class="size-3.5 text-teal-500" />{:else}<FileIcon class="size-3.5 {n.kind === 'neighbor' ? 'text-amber-400' : 'text-amber-600'}" />{/if}
				<button class="truncate hover:underline" onclick={() => (selected = stepId(n.key))}>{n.name}</button>
				{#if n.kind === 'neighbor'}<span class="text-muted-foreground">{t('knViaGraph')}</span>{/if}
			{/if}
		</div>
		{@render branch(n.children, depth + 1)}
	{/each}
{/snippet}

<style>
	:global(.kn-flow) {
		animation: kn-flow 0.8s linear infinite;
	}
	@keyframes kn-flow {
		to {
			stroke-dashoffset: -12;
		}
	}
	.kn-fresh {
		animation: kn-fresh 2s ease-out 3;
	}
	@keyframes kn-fresh {
		from {
			background-color: color-mix(in oklab, var(--color-primary, #0ea5e9) 18%, transparent);
		}
		to {
			background-color: transparent;
		}
	}
</style>
