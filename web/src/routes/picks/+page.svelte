<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { day } from '#lib/messages.ts';
	import { visitor } from '#lib/visitor.svelte.ts';

	// Someone opened this page without a list, or deleted it, perhaps in another tab.
	$effect(() => {
		if (visitor.ready && !visitor.saved && !visitor.loading) {
			void goto(resolve('/'), { replace: true });
		}
	});
</script>

<svelte:head>
	<title>{visitor.loading ? 'Finding your picks' : 'Your picks'} - Tsugimi</title>
</svelte:head>

<main class="wrap">
	<div class="results-head">
		<!-- One element for both, or screen readers wouldn't announce the change. -->
		<h1 aria-live="polite">
			{#if visitor.loading}Finding your picks{:else if visitor.saved}Your list is loaded{/if}
		</h1>
		{#if visitor.loading}
			<p>This takes a few seconds, or up to 20 when it’s busy.</p>
		{:else if visitor.saved}
			<p>It has {visitor.saved.entries.length} anime. Your picks will show up here soon.</p>
			<div class="list-line muted">
				<span>{visitor.saved.username}’s list, loaded {day(visitor.saved.loadedAt)}</span>
				<a class="quiet" href={resolve('/')}>Use another username</a>
			</div>
		{/if}
	</div>
	{#if visitor.loading}
		<ol class="picks waiting" aria-hidden="true">
			{#each { length: 10 }, n (n)}
				<li class="pick"><div class="poster" style:--n={n}></div></li>
			{/each}
		</ol>
	{/if}
</main>

<style>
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

	/* A pick is a row on phones and a poster with text below on wider screens. */
	.picks {
		display: grid;
		gap: 24px;
		margin: 0;
		padding: 20px 0 0;
		list-style: none;
	}
	.pick {
		display: grid;
		grid-template-columns: minmax(0, 2fr) minmax(0, 3fr);
		gap: 16px;
	}
	.poster {
		aspect-ratio: 2 / 3;
		border-radius: 4px;
		background: var(--raised);
	}
	@media (max-width: 639px) {
		.list-line span:first-child {
			flex-basis: 100%;
		}
	}
	@media (min-width: 640px) {
		.picks {
			grid-template-columns: repeat(auto-fill, minmax(200px, 1fr));
			gap: 40px 24px;
		}
		.pick {
			grid-template-columns: minmax(0, 1fr);
		}
	}

	/* The empty posters take turns lighting up. */
	.waiting .poster {
		animation: wait 2.4s infinite;
		animation-delay: calc(var(--n) * 0.16s);
	}
	@keyframes wait {
		0%,
		45%,
		100% {
			background: var(--raised);
		}
		15% {
			background: #5b4a57;
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.waiting .poster {
			animation: none;
		}
	}
</style>
