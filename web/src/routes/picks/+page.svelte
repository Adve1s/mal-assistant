<script lang="ts">
	import { tick } from 'svelte';
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { day, message, reloadMessage } from '#lib/messages.ts';
	import Picks from '#lib/Picks.svelte';
	import { visitor } from '#lib/visitor.svelte.ts';

	type Tab = 'main' | 'new';

	let tab = $state<Tab>('main');
	let title: HTMLElement;
	let bar = $state<HTMLElement>();
	let panel = $state<HTMLElement>();

	const { saved, picks, loading } = $derived(visitor);
	const popular = $derived(picks?.level === 'popular');
	const heading = $derived(
		loading ? 'Finding your picks' : popular ? 'Popular anime' : saved ? 'Your picks' : ''
	);
	const notice = $derived.by(() => {
		if (loading || !saved) return undefined;
		if (visitor.picksProblem) return message(visitor.picksProblem, saved.username);
		if (visitor.reloadProblem)
			return reloadMessage(visitor.reloadProblem, saved.loadedAt, visitor.now);
		return undefined;
	});

	// Also when the list is deleted, gets old or changes in another tab.
	$effect(() => {
		if (!visitor.ready || visitor.loading) return;
		if (visitor.saved) void visitor.show();
		else void goto(resolve('/'), { replace: true });
	});

	/** For buttons that go away while loading, or keyboard users would lose their place. */
	function load(start: () => void) {
		title.focus();
		start();
	}

	async function open(next: Tab) {
		tab = next;
		await tick(); // Or the browser would keep the scroll position within the previous tab.
		document.getElementById(`tab-${next}`)?.focus({ preventScroll: true });
		// From further down, go back to the start of the list.
		if (panel && bar && panel.getBoundingClientRect().top < bar.offsetHeight) {
			panel.scrollIntoView();
		}
	}

	function onkeydown(event: KeyboardEvent) {
		if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
		if (event.key === 'ArrowLeft' || event.key === 'ArrowRight') {
			void open(tab === 'main' ? 'new' : 'main');
		}
	}
</script>

<svelte:head>
	<title>{heading || 'Your picks'} - Tsugimi</title>
</svelte:head>

<main class="wrap">
	<div class="results-head">
		<!-- One element for all states, or screen readers wouldn't announce the change. -->
		<h1 aria-live="polite" tabindex="-1" bind:this={title}>{heading}</h1>
		{#if loading}
			<p>This takes a few seconds, or up to 20 when it’s busy.</p>
		{:else if saved}
			{#if picks?.level === 'popular'}
				<p>
					These are popular with everyone. Rate 5 anime you liked on MyAnimeList to get personal
					picks.
				</p>
			{:else if picks?.level === 'basic'}
				<p>Picks get better the more anime you rate on MyAnimeList.</p>
			{/if}
			<div class="list-line muted">
				<span>{saved.username}’s list, loaded {day(saved.loadedAt, visitor.now)}</span>
				<button class="quiet" onclick={() => load(() => void visitor.reload())}>Reload</button>
				<a class="quiet" href={resolve('/')}>Use another username</a>
			</div>
		{/if}
	</div>

	{#if notice}
		<div class="notice" role="alert">
			<strong>{notice.title}</strong>
			{notice.text}
			{#if visitor.picksProblem}
				<br /><button class="quiet" onclick={() => load(() => visitor.retry())}>Try again</button>
			{/if}
		</div>
	{/if}

	{#if loading}
		<div class="panel"><Picks /></div>
	{:else if picks}
		<div class="bar" bind:this={bar}>
			<div class="tabs" role="tablist" aria-label="Picks">
				{#each [['main', popular ? 'Popular' : 'For you'], ['new', 'New']] as const as [key, label] (key)}
					<button
						role="tab"
						id="tab-{key}"
						aria-controls="panel"
						aria-selected={tab === key}
						tabindex={tab === key ? 0 : -1}
						onclick={() => open(key)}
						{onkeydown}
					>
						{label} <span>{picks[key].picks.length}</span>
					</button>
				{/each}
			</div>
		</div>
		<div class="panel" id="panel" role="tabpanel" aria-labelledby="tab-{tab}" bind:this={panel}>
			{#if !picks[tab].picks.length}
				<p class="muted">There’s nothing here that you haven’t started yet.</p>
			{:else if tab === 'new' && !popular}
				<p class="muted">
					These are too new to have many ratings, so they’re matched on genre, studio and
					popularity.
				</p>
			{/if}
			<Picks picks={picks[tab].picks} />
		</div>
	{/if}
</main>

<style>
	/* Only focused by the script. */
	h1:focus-visible {
		outline: none;
	}
	.results-head {
		display: grid;
		gap: 8px;
		padding-top: clamp(12px, 3vw, 36px);
	}
	.list-line {
		display: flex;
		flex-wrap: wrap;
		gap: 0 20px;
		align-items: center;
	}
	.list-line span {
		overflow-wrap: anywhere;
	}
	@media (max-width: 639px) {
		.list-line span {
			flex-basis: 100%;
		}
	}
	.notice {
		margin-top: 20px;
	}

	/* Stays on screen, so the other tab is never a long scroll away. */
	.bar {
		position: sticky;
		z-index: 1;
		top: 0;
		margin-top: 16px;
		padding-top: 8px;
		border-bottom: 1px solid #4a404b;
		background: var(--ground);
	}
	.tabs {
		display: flex;
		gap: clamp(18px, 3vw, 32px);
	}
	[role='tab'] {
		min-height: 52px;
		margin-bottom: -1px;
		padding: 0;
		background: none;
		border: 0;
		border-bottom: 4px solid transparent;
		color: var(--muted);
		font: clamp(18px, 2.2vw, 24px) / 1.15 var(--display);
	}
	[role='tab'] span {
		margin-left: 2px;
		color: var(--muted);
		font:
			15px/1 'Zen Kaku Gothic New',
			system-ui,
			sans-serif;
	}
	[role='tab']:hover {
		color: var(--paper);
	}
	[role='tab'][aria-selected='true'] {
		border-bottom-color: var(--paper);
		color: var(--paper);
	}
	.panel {
		display: grid;
		gap: 20px;
		padding-top: 20px;
	}
</style>
