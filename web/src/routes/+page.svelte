<script lang="ts">
	import { onDestroy, tick } from 'svelte';
	import { resolve } from '$app/paths';
	import { message } from '#lib/messages.ts';
	import Shelf from '#lib/Shelf.svelte';
	import { visitor } from '#lib/visitor.svelte.ts';

	let input: HTMLInputElement;

	const failed = $derived(visitor.problem && message(visitor.problem, visitor.problem.username));

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		void visitor.load();
		if (!visitor.problem) return;
		await tick(); // The message has to be there first, because the field refers to it.
		input.focus();
	}

	onDestroy(() => (visitor.problem = undefined));
</script>

<svelte:head>
	<title>Tsugimi</title>
	<meta
		name="description"
		content="What to watch next: anime recommendations from your list on MyAnimeList. No sign-up."
	/>
</svelte:head>

<main>
	<Shelf />
	<div class="ask wrap">
		<div class="intro">
			<h1>What to watch next</h1>
			<p>
				Recommendations from your anime list on MyAnimeList.
				<span style="white-space: nowrap">No sign-up.</span>
			</p>
		</div>
		<form onsubmit={submit}>
			{#if failed}
				<!-- Focused, so that screen readers read it after coming back from the picks page. -->
				<div
					class="notice"
					role="alert"
					id="message"
					tabindex="-1"
					{@attach (box: HTMLElement) => box.focus()}
				>
					<strong>{failed.title}</strong>
					{failed.text}
				</div>
			{/if}
			<label for="username">MyAnimeList username</label>
			<!-- Without a name, so that the username can't get into the URL when the form is sent before the script runs. -->
			<input
				bind:this={input}
				bind:value={visitor.username}
				id="username"
				type="text"
				required
				maxlength="50"
				autocomplete="username"
				autocapitalize="none"
				spellcheck="false"
				aria-invalid={visitor.problem?.code === 'bad_request' || undefined}
				aria-describedby={failed && 'message'}
			/>
			<button class="primary">Show my picks</button>
			<small>
				By continuing you agree to the <a href={resolve('/privacy')}>privacy policy</a>.
			</small>
		</form>
	</div>
</main>

<style>
	.ask {
		display: grid;
		gap: 24px 64px;
		margin-top: clamp(28px, 4vw, 52px);
	}
	.ask .intro p {
		margin-top: 14px;
		max-width: 54ch;
		color: var(--muted);
	}
	form {
		display: grid;
		gap: 8px;
		align-content: start;
	}
	form label {
		font-weight: 700;
	}
	input {
		width: 100%;
		height: 52px;
		padding: 0 14px;
		border: 1px solid var(--line);
		border-radius: 4px;
		background: var(--raised);
		color: var(--paper);
		font: inherit;
		font-size: 18px;
	}
	form .primary {
		min-height: 52px;
		margin-top: 4px;
		font-size: 18px;
	}
	form small {
		color: var(--muted);
		font-size: 14px;
	}
	@media (min-width: 860px) {
		.ask {
			grid-template-columns: 1.25fr 1fr;
		}
	}
</style>
