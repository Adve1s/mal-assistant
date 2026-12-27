<script lang="ts">
	import { tick } from 'svelte';
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import type { Pick } from '#lib/api.ts';
	import FilterDialog from '#lib/FilterDialog.svelte';
	import {
		activeFilters,
		day,
		message,
		name,
		narrow,
		reloadMessage,
		updateMessage,
		type ActiveFilter
	} from '#lib/messages.ts';
	import Picks from '#lib/Picks.svelte';
	import Toast from '#lib/Toast.svelte';
	import { visitor } from '#lib/visitor.svelte.ts';

	type Tab = 'main' | 'new';

	const limits = { main: 20, new: 10 }; // The most picks that the server gives for a tab.

	let tab = $state<Tab>('main');
	let title: HTMLElement;
	let bar = $state<HTMLElement>();
	let panel = $state<HTMLElement>();
	let dialog = $state<{ open: () => void }>();
	let filterButton = $state<HTMLElement>();
	/** The anime that was just hidden, for as long as it can be undone. */
	let lastHidden = $state.raw<Pick>();
	let place = 0; // Where it was.
	let toast: { focus: () => void } | undefined;

	const { saved, picks, loading } = $derived(visitor);
	const popular = $derived(picks?.level === 'popular');
	// It can also be brought back in the filters or another tab.
	const undoable = $derived(
		lastHidden && saved?.notInterested.includes(lastHidden.id) ? lastHidden : undefined
	);
	const active = $derived(saved ? activeFilters(saved.filters) : []);
	// Those of the picks on screen, which can still be from before the last change.
	const filtered = $derived(
		visitor.picksFor !== undefined && activeFilters(visitor.picksFor.filters).length > 0
	);
	const noMatches = $derived(
		filtered && picks && !picks.main.picks.length && !picks.new.picks.length
	);
	const heading = $derived.by(() => {
		if (loading) return 'Finding your picks';
		if (!saved) return '';
		if (noMatches) return 'No matches';
		return popular ? 'Popular anime' : 'Your picks';
	});
	const tabs = $derived([
		['main', popular ? 'Popular' : 'For you'] as const,
		['new', 'New'] as const
	]);
	const tabNote = $derived.by(() => {
		if (!picks) return '';
		const count = picks[tab].picks.length;
		if (filtered && picks[tab].matching < limits[tab]) return narrow(count);
		if (!count) return 'There’s nothing here that you haven’t started yet.';
		if (tab === 'new' && !popular)
			return 'These are too new to have many ratings, so they’re matched on genre, studio and popularity.';
		return '';
	});
	/** What the filters lead to, for the dialog that covers the picks. */
	const status = $derived.by(() => {
		if (visitor.picksProblem) {
			const { title, text } = updateMessage(visitor.picksProblem);
			return `${title}. ${text}`;
		}
		return picks
			? tabs.map(([key, label]) => `${label}: ${picks[key].picks.length}`).join(', ')
			: '';
	});
	const notice = $derived.by(() => {
		if (loading || !saved) return undefined;
		if (visitor.picksProblem)
			return picks
				? updateMessage(visitor.picksProblem)
				: message(visitor.picksProblem, saved.username);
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

	async function hide(pick: Pick, event: MouseEvent) {
		place = picks?.[tab].picks.indexOf(pick) ?? 0;
		lastHidden = pick;
		const done = visitor.hide(pick.id);
		await tick();
		// Without a mouse or touch, the toast would be too far away.
		if (event.detail === 0) toast?.focus();
		else focusPick();
		await done;
		await tick();
		// The new order can have moved the focused pick, which takes the focus away.
		if (document.activeElement === document.body) focusPick();
	}

	async function undo() {
		if (!undoable) return;
		const { id } = undoable;
		title.focus({ preventScroll: true }); // The button goes away.
		lastHidden = undefined;
		await visitor.unhide(id);
		await tick();
		if (document.activeElement !== title) return; // The visitor has moved on.
		panel?.querySelector<HTMLElement>(`[data-id="${id}"]`)?.focus({ preventScroll: true });
	}

	/** The pick itself and not its link or button, so that a key that is held down does nothing. */
	function focusPick() {
		const items = panel?.querySelectorAll<HTMLElement>('[data-id]');
		const item = items?.[Math.min(place, items.length - 1)];
		(item ?? title).focus({ preventScroll: true });
	}

	async function removeFilter(filter: ActiveFilter, place: number) {
		void visitor.filter(filter.without);
		await tick();
		const rest = panel?.querySelectorAll<HTMLElement>('.active-filter');
		(rest?.[Math.min(place, rest.length - 1)] ?? filterButton)?.focus({ preventScroll: true });
	}

	async function open(next: Tab) {
		tab = next;
		await tick(); // Or the browser would keep the scroll position within the previous tab.
		document.getElementById(`tab-${next}`)?.focus({ preventScroll: true });
		toStart();
	}

	/** From further down, goes back to the start of the list. */
	function toStart() {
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
			{#if noMatches}
				<p>Remove a filter to see picks again.</p>
			{:else if picks?.level === 'popular'}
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
				<br /><button class="quiet" onclick={() => load(() => visitor.retryPicks())}>
					Try again
				</button>
			{/if}
		</div>
	{/if}

	{#if loading}
		<div class="panel"><Picks /></div>
	{:else if picks}
		<div class="bar" bind:this={bar}>
			<div class="tabs" role="tablist" aria-label="Picks">
				{#each tabs as [key, label] (key)}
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
			<button
				class="secondary"
				aria-haspopup="dialog"
				bind:this={filterButton}
				onclick={() => dialog?.open()}
			>
				Filters{active.length ? ` (${active.length})` : ''}
			</button>
		</div>
		<div
			class={['panel', visitor.updating && 'updating']}
			id="panel"
			role="tabpanel"
			aria-labelledby="tab-{tab}"
			aria-busy={visitor.updating}
			bind:this={panel}
		>
			{#if active.length}
				<div class="active-filters">
					{#each active as filter, place (filter.label)}
						<button
							class="active-filter"
							aria-label="Remove filter {filter.label}"
							onclick={() => removeFilter(filter, place)}
						>
							{filter.label}
							<svg
								width="12"
								height="12"
								viewBox="0 0 12 12"
								stroke="currentColor"
								stroke-width="2"
								aria-hidden="true"
							>
								<path d="m1 1 10 10M11 1 1 11" />
							</svg>
						</button>
					{/each}
				</div>
			{/if}
			<!-- Always there, or screen readers wouldn't announce a change. -->
			<p class="muted note" aria-live="polite">{tabNote}</p>
			<Picks picks={picks[tab].picks} onhide={hide} />
		</div>
		{#if saved}
			<FilterDialog
				bind:this={dialog}
				filters={saved.filters}
				hidden={saved.notInterested.length}
				{status}
				onchanged={toStart}
			/>
		{/if}
	{/if}
	<Toast
		bind:this={toast}
		onleave={focusPick}
		text={undoable && `${name(undoable)} is hidden, and anime like it will rank lower.`}
		action="Undo"
		onaction={undo}
		onclose={() => (lastHidden = undefined)}
	/>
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
		display: flex;
		gap: 12px;
		align-items: center;
		justify-content: space-between;
		margin-top: 16px;
		padding-top: 8px;
		border-bottom: 1px solid #4a404b;
		background: var(--ground);
	}
	.bar .secondary {
		min-height: 44px;
		margin-bottom: 8px;
		padding: 8px 16px;
	}
	.tabs {
		display: flex;
		align-self: stretch;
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
	/* Or the bar would need two lines on the smallest phones. */
	@media (max-width: 359px) {
		.tabs {
			gap: 12px;
		}
		.bar .secondary {
			padding-inline: 8px;
		}
		[role='tab'] {
			font-size: 16px;
		}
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
	/* Takes no space, but unlike with display: none, screen readers still follow it. */
	.note:empty {
		position: absolute;
	}
	/* Only when it takes long enough to notice. */
	.updating :global(.picks) {
		opacity: 0.5;
		transition: opacity 0.2s 0.3s;
	}
	.active-filters {
		display: flex;
		flex-wrap: wrap;
		gap: 10px;
	}
	.active-filter {
		min-height: 48px;
		padding: 8px 14px;
		border: 0;
		border-radius: 4px;
		background: var(--raised);
	}
	.active-filter:hover {
		background: #3d343e;
	}
	.active-filter svg {
		margin-left: 6px;
	}
</style>
