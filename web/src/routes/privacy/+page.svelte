<script lang="ts">
	const contact = 'tsugimi@adveis.dev';
</script>

<svelte:head>
	<title>Privacy policy - Tsugimi</title>
</svelte:head>

<!-- docs/SPEC.md, "Privacy", has what the code must do to keep these promises. Change the date with the text. -->
<main class="wrap">
	<h1>Privacy policy</h1>
	<p class="muted">Last changed on 27 December 2026.</p>
	<p>
		Tsugimi recommends anime from your list on MyAnimeList. It has no accounts, ads, analytics or
		cookies. Your list is saved in your browser, not on the server.
	</p>
	<p>
		Tsugimi is a personal project by Adveis, who is responsible for your data. For questions, write
		to
		<a href="mailto:{contact}">{contact}</a>.
	</p>

	<h2>What happens with your list</h2>
	<p>
		When you press “Show my picks”, your browser sends your username to the Tsugimi server, which
		asks MyAnimeList for your public anime list and passes it on to your browser. To find picks,
		your browser sends the list back to the server, with your filters and the anime you hid. Your
		username isn’t sent again for this.
	</p>
	<p>
		The list is loaded from MyAnimeList again when you press “Reload”, and when you open Tsugimi and
		your saved list is over a day old.
	</p>
	<p>
		The server has all of this in memory only while it answers. It doesn’t save it, write it to a
		log or use it for anything else.
	</p>

	<h2>What your browser keeps</h2>
	<p>
		Your username, list, filters and hidden anime stay in your browser’s storage, so that you don’t
		have to start over. After 30 days without loading your list again they are no longer used, and
		they are deleted the next time you open Tsugimi. “Clear saved list”, at the bottom of the page
		when there is a list, deletes them at once.
	</p>

	<h2>What the server keeps</h2>
	<ul>
		<li>
			Your IP address, in memory only, to limit how many requests one connection can send. It’s
			dropped 10 minutes after your last request.
		</li>
		<li>
			A log of requests with the time, the type of request, the result and how long it took. When
			something fails, it can also have the page’s address and details that your browser sends, such
			as its name and version. It never has your username, list or IP address. The log has a fixed
			size, so its oldest entries are deleted as new ones come in.
		</li>
	</ul>

	<h2>Who else gets data</h2>
	<ul>
		<li>
			MyAnimeList, which is outside the EU, gets your username from the Tsugimi server so that it
			can send your list. It doesn’t get your IP address with it. Cover images come straight from
			MyAnimeList, so your browser shows it your IP address, as when you visit any website. What it
			does with this data is in
			<a href="https://myanimelist.net/about/privacy_policy">its own privacy policy</a>.
		</li>
		<li>Akamai (Linode) hosts the server, in Germany. All traffic passes through its network.</li>
		<li>
			If you send an email, the email providers involved handle it. Your email is kept only as long
			as it’s needed to help you.
		</li>
	</ul>
	<p>Your data is never sold or used for ads.</p>

	<h2>Why this is allowed</h2>
	<p>
		Your username and list are used with your consent, to find the picks you ask for. You can
		withdraw it at any time with “Clear saved list”, which doesn’t change what happened before.
		Using your IP address, keeping a log and answering emails are based on legitimate interest:
		keeping the site working and safe from abuse, and being able to reply to you.
	</p>

	<h2>Your rights</h2>
	<p>
		You can ask what data there is about you, get a copy, have it corrected or deleted, and limit or
		object to its use. The server has nothing saved about you, so this mostly concerns emails you’ve
		sent. You can also complain to the data protection authority where you live.
	</p>

	<h2>Children</h2>
	<p>
		Tsugimi isn’t meant for children under 13, or under 16 in Europe. Please don’t use it if you’re
		younger.
	</p>

	<h2 id="abuse">Contact and abuse</h2>
	<p>
		If someone misuses Tsugimi, or you find a security problem or something that shouldn’t be here,
		write to <a href="mailto:{contact}">{contact}</a>. You can also write there about anything else.
	</p>

	<h2>Changes</h2>
	<p>
		Changes to this policy appear here with a new date. If Tsugimi ever wants to use your data in a
		new way, it will ask you first.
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
	ul {
		display: grid;
		gap: 10px;
		margin: 0;
		padding-left: 22px;
	}
	a {
		overflow-wrap: anywhere;
	}
</style>
