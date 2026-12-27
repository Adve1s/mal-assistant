<!-- A message at the bottom of the screen with a button, which goes away by itself. -->
<script lang="ts">
	let {
		text,
		action,
		onaction,
		onclose,
		onleave
	}: {
		text?: string;
		action: string;
		onaction: () => void;
		onclose: () => void;
		onleave: () => void; // Called instead of moving on with Tab, because the toast is far from what it is about.
	} = $props();

	let button = $state<HTMLElement>();

	export function focus() {
		button?.focus();
	}

	function onkeydown(event: KeyboardEvent) {
		if (event.key === 'Tab') {
			event.preventDefault();
			onleave();
		}
		// The key that opened the toast can still be held down.
		if (event.repeat) event.preventDefault();
	}

	const showFor = 10_000;

	/** Closes it later, but not while someone is about to use it. */
	function closeLater(box: HTMLElement) {
		let timer = setTimeout(close, showFor);
		function close() {
			if (box.matches(':hover, :focus-within')) timer = setTimeout(close, showFor / 5);
			else onclose();
		}
		return () => clearTimeout(timer);
	}
</script>

<!-- Always there, or screen readers wouldn't announce the text. -->
<div role="status">
	{#if text}
		{#key text}
			<div class="toast" {@attach closeLater}>
				<span>{text}</span>
				<button class="quiet" bind:this={button} onclick={onaction} {onkeydown}>{action}</button>
			</div>
		{/key}
	{/if}
</div>

<style>
	.toast {
		position: fixed;
		z-index: 1;
		inset: auto 16px 16px;
		display: flex;
		gap: 8px 20px;
		align-items: center;
		justify-content: space-between;
		max-width: 520px;
		margin-inline: auto;
		padding: 10px 18px;
		border-radius: 4px;
		background: var(--paper);
		color: var(--ground);
		box-shadow: 0 6px 24px rgb(0 0 0 / 0.45);
	}
	span {
		overflow-wrap: anywhere;
	}
	.quiet {
		flex: none;
		min-width: 44px;
		font-weight: 700;
		text-decoration-color: currentColor;
	}
</style>
