<svelte:head>
	<title>Privacy policy - Tsugimi</title>
</svelte:head>

<!-- docs/SPEC.md, "Privacy", has what the code must do to keep these promises. Change the date with the text. -->
<main class="wrap">
	<h1>Privacy policy</h1>
	<p class="muted">Last changed on 27 December 2026.</p>
	<p>Tsugimi is made by Adveis. It has no accounts, ads, analytics or cookies.</p>

	<h2>Your list</h2>
	<p>
		To find your picks, the Tsugimi server gets your public anime list from MyAnimeList with your
		username. It doesn’t save or log either of them.
	</p>
	<p>
		Your username, list, filters and hidden anime are saved in your browser. They expire 30 days
		after the list was last loaded, and “Clear saved list” deletes them at once.
	</p>

	<h2>Your IP address</h2>
	<p>
		The server keeps your IP address in memory for about 10 minutes, to limit abuse. It’s never
		logged. The log only has technical details of requests, such as the time, the result and the
		type of browser.
	</p>
	<p>
		Cover images load from MyAnimeList, so it sees your IP address too. See
		<a href="https://myanimelist.net/about/privacy_policy">its privacy policy</a>.
	</p>

	<h2>Children</h2>
	<p>Tsugimi isn’t meant for children under 13, or under 16 in Europe.</p>

	<h2 id="contact">Contact and abuse</h2>
	<p>
		For questions, requests about your data or to report abuse, write to
		<a href="mailto:tsugimi@adveis.dev">tsugimi@adveis.dev</a>.
	</p>
</main>

<style>
	main {
		display: grid;
		gap: 14px;
		align-content: start;
		padding-top: clamp(12px, 3vw, 36px);
	}
	main > * {
		max-width: 68ch;
	}
	h1,
	h2 {
		max-width: none;
	}
	h2 {
		margin-top: 22px;
		font-size: clamp(20px, 2.2vw, 24px);
	}
</style>
