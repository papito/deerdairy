<script lang="ts">
	import type { Snippet } from "svelte";
	import Message from "../controls/Message.svelte";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";

	type Props = {
		title: string;
		/** Moves the focus to the title even if there is a field, because the text between them is important. */
		focusTitle?: boolean;
		children: Snippet;
	};

	const { title, focusTitle, children }: Props = $props();

	const notices = {
		passphrase_changed: m.notice_passphrase_changed,
		passphrase_kept: m.notice_passphrase_kept,
		passphrase_unsure: m.notice_passphrase_unsure,
		key_changed: m.notice_key_changed,
		key_kept: m.notice_key_kept,
		key_unsure: m.notice_key_unsure,
		key_useless: m.notice_key_useless,
		aside: m.notice_aside,
		text_unsaved: m.notice_text_unsaved,
		files_unsaved: m.notice_files_unsaved,
	};

	// Without this, the focus would be lost when the previous screen disappears.
	function focus(main: HTMLElement) {
		((!focusTitle && main.querySelector("input")) || main.querySelector("h1"))?.focus();
	}
</script>

<main {@attach focus}>
	<div class="card">
		<p class="brand">{m.app_name()}</p>
		<h1 tabindex="-1">{title}</h1>
		{#if server.notice && !server.isOpen}
			<Message>
				{notices[server.notice]()}
				{#if server.notice === "aside"}<span translate="no">{server.state.setAside?.folder}</span>{/if}
			</Message>
		{/if}
		{#if server.state.settings && (server.view === "none" || server.view === "locked")}
			<Message kind="warning">
				{server.state.settings === "damaged" ? m.settings_damaged() : m.settings_unreadable()}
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
		width: min(100%, 27em);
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
		font-size: var(--title-size);
		font-weight: 650;
		line-height: 1.2;
		outline: none;
	}

	.card > :global(h2) {
		margin-top: calc(var(--unit) * 3);
	}

	@media print {
		main {
			min-height: 0;
		}

		.card {
			box-shadow: none;
		}
	}
</style>
