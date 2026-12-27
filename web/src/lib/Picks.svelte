<!-- Picks as a grid of posters, or empty posters while there are none yet. -->
<script lang="ts">
	import type { Pick } from './api';
	import { facts, name, reason, sequels } from './messages';

	let { picks, onhide }: { picks?: Pick[]; onhide?: (pick: Pick, event: MouseEvent) => void } =
		$props();

	/** MAL has each cover in two sizes. The API gives the large one, whose name ends with an l. */
	function sizes(picture: string): string | undefined {
		const small = picture.replace(/l(\.\w+)$/, '$1');
		return small === picture ? undefined : `${small} 225w, ${picture} 425w`;
	}
</script>

{#if picks}
	<ol class="picks">
		{#each picks as pick (pick.id)}
			<!-- Focused after another pick is hidden, or after this one is back. -->
			<li class="pick" data-id={pick.id} tabindex="-1">
				<!-- The title is the same link, so keyboards and screen readers skip this one. -->
				<a
					class="poster"
					href="https://myanimelist.net/anime/{pick.id}"
					target="_blank"
					tabindex="-1"
					aria-hidden="true"
				>
					{#if pick.picture}
						<img
							alt=""
							loading="lazy"
							sizes="(min-width: 640px) 230px, 40vw"
							srcset={sizes(pick.picture)}
							src={pick.picture}
						/>
					{/if}
				</a>
				<div class="text">
					<h2>
						<a href="https://myanimelist.net/anime/{pick.id}" target="_blank">{name(pick)}</a>
					</h2>
					{#if pick.englishTitle}<p class="muted">{pick.title}</p>{/if}
					<p class="muted">{facts(pick)}</p>
					{#if pick.sequels}<p class="muted">{sequels(pick)}</p>{/if}
					{#if pick.planned}<p class="planned">Plan to watch</p>{/if}
					{#if pick.because || pick.sharedGenres}
						<p class="reason">
							{#each reason(pick) as part, i (i)}{#if i % 2}<b>{part}</b>{:else}{part}{/if}{/each}
						</p>
					{/if}
					<button
						class="quiet dismiss"
						aria-label="Hide {name(pick)} and show fewer like it"
						title="Hide this and show fewer like it"
						onclick={(event) => onhide?.(pick, event)}
					>
						Hide
					</button>
				</div>
			</li>
		{/each}
	</ol>
{:else}
	<ol class="picks waiting" aria-hidden="true">
		{#each { length: 10 }, n (n)}
			<li class="pick"><div class="poster" style:--n={n}></div></li>
		{/each}
	</ol>
{/if}

<style>
	/* A pick is a row on phones and a poster with text below on wider screens. */
	.picks {
		display: grid;
		gap: 24px;
		margin: 0;
		padding: 0;
		list-style: none;
	}
	.pick {
		display: grid;
		grid-template-columns: minmax(0, 2fr) minmax(0, 3fr);
		gap: 16px;
	}
	.poster {
		display: block;
		aspect-ratio: 2 / 3;
		align-self: start;
		border-radius: 4px;
		overflow: hidden;
		background: var(--raised);
	}
	img {
		display: block;
		width: 100%;
		height: 100%;
		object-fit: cover;
	}
	.text {
		display: flex;
		flex-direction: column;
		align-items: flex-start;
	}
	h2 {
		font:
			700 18px/1.3 'Zen Kaku Gothic New',
			system-ui,
			sans-serif;
		text-wrap: wrap;
		overflow-wrap: anywhere;
	}
	h2 a {
		text-decoration: none;
	}
	h2 a:hover {
		text-decoration: underline;
	}
	.muted,
	.planned {
		font-size: 14px;
	}
	.planned {
		margin-top: 6px;
		color: var(--next);
		font-weight: 700;
	}
	.reason {
		margin-top: 10px;
		font-size: 15px;
	}
	.dismiss {
		min-width: 44px;
		margin-top: auto;
		color: var(--muted);
		font-size: 14px;
		text-align: left;
		text-decoration-color: transparent;
	}
	.dismiss:hover {
		text-decoration-color: currentColor;
	}
	@media (min-width: 640px) {
		.picks {
			grid-template-columns: repeat(auto-fill, minmax(200px, 1fr));
			gap: 40px 24px;
		}
		.pick {
			grid-template-columns: minmax(0, 1fr);
			grid-template-rows: auto 1fr;
			gap: 12px;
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
