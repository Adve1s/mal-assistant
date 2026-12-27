<script lang="ts">
	import '../app.css';
	import { afterNavigate, goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import favicon from '#lib/favicon.svg';
	import textFont from '#lib/fonts/zen-kaku-gothic-new-400.woff2';
	import titleFont from '#lib/fonts/dela-gothic-one.woff2';
	import { visitor } from '#lib/visitor.svelte.ts';
	import type { LayoutProps } from './$types';

	let { children }: LayoutProps = $props();

	afterNavigate(({ type, to }) => {
		if (type !== 'enter') return;
		visitor.restore();
		// Someone who comes back goes straight to the picks.
		if (visitor.saved && to?.route.id === '/') void goto(resolve('/picks'), { replaceState: true });
	});
</script>

<svelte:window onstorage={() => visitor.restore()} />

<svelte:head>
	<link rel="icon" href={favicon} />
	{#each [textFont, titleFont] as font (font)}
		<link rel="preload" href={font} as="font" type="font/woff2" crossorigin="anonymous" />
	{/each}
</svelte:head>

<header class="top wrap"><a class="wordmark" href={resolve('/')}>Tsugimi</a></header>

{@render children()}

<footer>
	<div class="wrap">
		<p class="muted">
			Anime data from <a href="https://myanimelist.net">MyAnimeList</a>. Tsugimi isn’t affiliated
			with or endorsed by MyAnimeList.
		</p>
		{#if visitor.saved}
			<button class="quiet" onclick={() => visitor.forget()}>Delete my data</button>
		{/if}
		<a href={resolve('/privacy')}>Privacy policy</a>
	</div>
</footer>
