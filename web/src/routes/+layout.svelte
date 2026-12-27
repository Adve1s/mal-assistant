<script lang="ts">
	import '../app.css';
	import { afterNavigate, goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { contact } from '#lib/contact.ts';
	import favicon from '#lib/favicon.svg';
	import textFont from '#lib/fonts/zen-kaku-gothic-new-400.woff2';
	import titleFont from '#lib/fonts/dela-gothic-one.woff2';
	import * as storage from '#lib/storage.ts';
	import { visitor } from '#lib/visitor.svelte.ts';
	import type { LayoutProps } from './$types';

	let { children }: LayoutProps = $props();

	afterNavigate(({ type, to }) => {
		// Leaving the picks page also stops the loading.
		if (to?.route.id !== '/picks') visitor.cancel();
		if (type !== 'enter') return;
		visitor.restore();
		// Someone who comes back goes straight to the picks.
		if (visitor.saved && to?.route.id === '/') void goto(resolve('/picks'), { replace: true });
	});

	// Another tab changed the storage. After a deletion, this tab mustn't store a list that it still loads.
	function onstorage(event: StorageEvent) {
		if (storage.wasRemoved(event)) visitor.forget();
		else visitor.restore();
	}
</script>

<svelte:window
	{onstorage}
	onpageshow={(e: PageTransitionEvent) => e.persisted && visitor.restore()}
/>
<svelte:document
	onvisibilitychange={() => document.visibilityState === 'visible' && visitor.restore()}
/>

<svelte:head>
	<link rel="icon" href={favicon} />
	{#each [textFont, titleFont] as font (font)}
		<link rel="preload" href={font} as="font" type="font/woff2" crossorigin="anonymous" />
	{/each}
</svelte:head>

<header class="top wrap">
	<a class="wordmark" href={resolve('/')}>Tsugimi</a>
</header>

{@render children()}

<footer>
	<div class="wrap">
		<p class="muted">
			Anime data from <a href="https://myanimelist.net">MyAnimeList</a>. Tsugimi isn’t affiliated
			with or endorsed by MyAnimeList.
		</p>
		{#if visitor.saved}
			<button class="quiet" onclick={() => visitor.forget()}>Clear saved list</button>
		{/if}
		<a href={resolve('/privacy')}>Privacy policy</a>
		<a href="mailto:{contact}">Contact or report abuse</a>
	</div>
</footer>
