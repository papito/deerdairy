<script lang="ts">
	import type { Snippet } from "svelte";
	import Message from "../controls/Message.svelte";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";

	const { title, children }: { title: string; children: Snippet } = $props();

	// Without this, the focus would be lost when the previous screen disappears.
	function focus(main: HTMLElement) {
		(main.querySelector("input") ?? main.querySelector("h1"))?.focus();
	}
</script>

<main {@attach focus}>
	<div class="card">
		<p class="brand">{m.app_name()}</p>
		<h1 tabindex="-1">{title}</h1>
		{#if server.settingsProblem && (server.view === "none" || server.view === "locked")}
			<Message kind="warning">
				{server.settingsProblem === "damaged" ? m.settings_damaged() : m.settings_unreadable()}
			</Message>
		{/if}
		{@render children()}
	</div>
</main>

<style>
	main {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		place-items: center;
		min-height: 100dvh;
		padding: var(--page-margin);
	}

	.card {
		display: flex;
		flex-direction: column;
		gap: calc(var(--unit) * 4);
		width: min(100%, 23em);
		padding: calc(var(--unit) * 8);
		border: 1px solid transparent;
		border-radius: calc(var(--corner) * 1.5);
		background: var(--paper);
		box-shadow: var(--shadow);
	}

	.brand {
		font-weight: 700;
	}

	h1 {
		font-size: var(--heading-2-size);
		font-weight: 650;
		line-height: 1.2;
		outline: none;
	}
</style>
