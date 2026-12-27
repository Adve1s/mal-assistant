<!-- The filters: a sheet from the bottom on phones, a panel at the side on wider screens. -->
<script lang="ts">
	import { tick } from 'svelte';
	import type { Filters, Genre } from './api';
	import { activeFilters, lengths, message, popularities } from './messages';
	import { visitor } from './visitor.svelte';

	let {
		filters,
		hidden,
		status,
		onchanged
	}: {
		filters: Filters;
		hidden: number;
		status: string;
		onchanged: () => void; // Called on closing, if any filter was changed.
	} = $props();

	// The others are behind a button, because there are over 70.
	const common = [
		'Action',
		'Adventure',
		'Comedy',
		'Drama',
		'Fantasy',
		'Horror',
		'Mystery',
		'Psychological',
		'Romance',
		'School',
		'Sci-Fi',
		'Slice of Life',
		'Sports',
		'Supernatural'
	];

	let dialog: HTMLDialogElement;
	let closeButton: HTMLElement;
	let options = $state<HTMLElement>();
	let all = $state(false);
	/** The less common genres that were on when the filters were opened. They must not move or go away. */
	let extra = $state.raw<number[]>([]);
	let before: Filters;

	const chosen = $derived(new Set(filters.genres.map((genre) => genre.id)));
	const genres = $derived.by(() => {
		const known = visitor.genres ?? [];
		const first = known.filter((genre) => common.includes(genre.name) || extra.includes(genre.id));
		// The others come after them, so that nothing moves.
		return all ? [...first, ...known.filter((genre) => !first.includes(genre))] : first;
	});

	const failed = $derived(visitor.genresProblem && message(visitor.genresProblem, ''));

	export function open() {
		all = false;
		extra = [...chosen];
		before = filters;
		void visitor.loadGenres();
		dialog.showModal();
	}

	async function showAll() {
		const shown = genres.length;
		all = true;
		await tick();
		// The button is gone, so go to the first genre that is new.
		options?.querySelectorAll('input')[shown]?.focus();
	}

	function toggle(genre: Genre) {
		const rest = filters.genres.filter((other) => other.id !== genre.id);
		void visitor.filter({ genres: chosen.has(genre.id) ? rest : [...rest, genre] });
	}

	function clear() {
		void visitor.filter({
			length: undefined,
			popularity: undefined,
			hidePlanned: false,
			genres: []
		});
	}

	/** Runs an action whose button goes away, without losing the place of keyboard users. */
	function leaving(action: () => void) {
		closeButton.focus();
		action();
	}
</script>

{#snippet choice(key: 'length' | 'popularity', heading: string, labels: Record<string, string>)}
	<fieldset>
		<legend>{heading}</legend>
		<div class="options">
			{#each [[undefined, 'Any'], ...Object.entries(labels)] as [value, label] (label)}
				<label class="option">
					<input
						type="radio"
						name={key}
						checked={filters[key] === value}
						onchange={() => visitor.filter({ [key]: value })}
					/>
					<span>{label}</span>
				</label>
			{/each}
		</div>
	</fieldset>
{/snippet}

<!-- A click on the dialog itself is one outside its content, on the backdrop. -->
<dialog
	bind:this={dialog}
	aria-labelledby="filters-title"
	onclose={() => filters !== before && onchanged()}
	onclick={(event) => event.target === dialog && dialog.close()}
>
	<div class="content">
		<div class="scroll">
			<!-- svelte-ignore a11y_autofocus -->
			<h2 id="filters-title" tabindex="-1" autofocus>Filters</h2>
			{@render choice('length', 'Length with all sequels', lengths)}
			{@render choice('popularity', 'Popularity', popularities)}
			<label class="check">
				<input
					type="checkbox"
					checked={filters.hidePlanned}
					onchange={() => visitor.filter({ hidePlanned: !filters.hidePlanned })}
				/>
				Hide anime you plan to watch
			</label>
			{#if hidden}
				<div class="hidden-anime">
					<p>You’ve hidden {hidden} anime from your picks.</p>
					<button class="quiet" onclick={() => leaving(() => void visitor.unhide())}>
						Stop hiding {hidden === 1 ? 'it' : 'them'}
					</button>
				</div>
			{/if}
			<fieldset>
				<legend>Any of these genres</legend>
				{#if visitor.genres}
					<div class="options" bind:this={options}>
						{#each genres as genre (genre.id)}
							<label class="option">
								<input
									type="checkbox"
									checked={chosen.has(genre.id)}
									onchange={() => toggle(genre)}
								/>
								<span>{genre.name}</span>
							</label>
						{/each}
					</div>
					{#if genres.length < visitor.genres.length}
						<button class="quiet" onclick={showAll}>Show all {visitor.genres.length} genres</button>
					{/if}
				{:else if failed}
					<p role="alert">Couldn’t load the genres. {failed.title}. {failed.text}</p>
					<button class="quiet" onclick={() => leaving(() => void visitor.loadGenres())}>
						Try again
					</button>
				{/if}
			</fieldset>
		</div>
		<div class="done">
			<p role="status">{status}</p>
			{#if visitor.picksProblem}
				<button class="secondary" onclick={() => leaving(() => visitor.retryPicks())}>
					Try again
				</button>
			{/if}
			<button
				class="secondary"
				disabled={!activeFilters(filters).length}
				onclick={() => leaving(clear)}
			>
				Clear filters
			</button>
			<button class="primary" bind:this={closeButton} onclick={() => dialog.close()}>Close</button>
		</div>
	</div>
</dialog>

<style>
	dialog {
		position: fixed;
		inset: auto 0 0;
		width: 100%;
		max-width: none;
		max-height: 88dvh;
		margin: 0;
		padding: 0;
		border: 0;
		background: var(--raised);
		color: var(--paper);
	}
	dialog[open] {
		display: flex;
	}
	dialog::backdrop {
		background: rgb(20 16 20 / 0.6);
	}
	.content {
		display: flex;
		flex: 1;
		flex-direction: column;
		min-width: 0;
	}
	.scroll {
		flex: 1;
		overflow-y: auto;
		overscroll-behavior: contain;
		padding: 20px var(--gutter);
	}
	/* Only focused by the script. */
	h2:focus-visible {
		outline: none;
	}
	fieldset {
		margin: 24px 0 0;
		padding: 0;
		border: 0;
	}
	legend {
		margin-bottom: 10px;
		padding: 0;
		font-weight: 700;
	}
	.options {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
	}
	.option {
		position: relative;
	}
	.option input {
		position: absolute;
		inset: 0;
		width: 100%;
		height: 100%;
		margin: 0;
		opacity: 0;
		cursor: pointer;
	}
	.option span {
		display: block;
		padding: 9px 14px;
		border: 1px solid var(--line);
		border-radius: 4px;
	}
	.option input:checked + span {
		border-color: var(--paper);
		background: var(--paper);
		color: var(--ground);
		font-weight: 700;
	}
	.option input:focus-visible + span {
		outline: 3px solid var(--next);
		outline-offset: 2px;
	}
	.check {
		display: flex;
		gap: 12px;
		align-items: center;
		min-height: 44px;
		margin-top: 16px;
	}
	.check input {
		width: 22px;
		height: 22px;
		margin: 0;
		accent-color: var(--paper);
	}
	.hidden-anime {
		margin-top: 24px;
	}
	.done {
		display: flex;
		flex-wrap: wrap;
		gap: 10px 12px;
		padding: 14px var(--gutter);
		border-top: 1px solid #4a404b;
	}
	.done p {
		flex-basis: 100%;
	}
	.done .primary {
		flex: 1;
	}
	.done .secondary:disabled {
		opacity: 0.5;
		cursor: default;
	}
	@media (min-width: 860px) {
		dialog {
			--gutter: 28px;
			inset: 0 0 0 auto;
			width: 440px;
			height: 100dvh;
			max-height: none;
		}
	}
</style>
