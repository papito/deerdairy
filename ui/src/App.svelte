<script lang="ts">
	import { flushSync } from "svelte";
	import { on } from "svelte/events";
	import { m } from "./paraglide/messages.js";
	import Gone from "./screens/Gone.svelte";
	import Locked from "./screens/Locked.svelte";
	import NewPassphrase from "./screens/NewPassphrase.svelte";
	import NoSession from "./screens/NoSession.svelte";
	import OlderCopies from "./screens/OlderCopies.svelte";
	import Open from "./screens/Open.svelte";
	import Problem from "./screens/Problem.svelte";
	import Setup from "./screens/Setup.svelte";
	import { server } from "./server.svelte.ts";

	const screens = {
		starting: undefined,
		no_session: NoSession,
		none: Setup,
		locked: Locked,
		open: Open,
		new_passphrase: NewPassphrase,
		problem: Problem,
		gone: Gone,
	};
	const Current = $derived(screens[server.view]);

	/** The styles for these are in design.css. The locked screen has the default look, because the journal keeps these settings. */
	const looks = ["interfaceFont", "writingFont", "interfaceTextSize", "writingTextSize"] as const;

	$effect.pre(() => {
		const { settings } = server;
		const { dataset } = document.documentElement;
		for (const look of looks) {
			if (settings) dataset[look] = settings[look];
			else delete dataset[look];
		}
		if (settings?.theme) dataset.theme = settings.theme;
		else if (settings) delete dataset.theme;
	});

	function closeOlderCopies() {
		server.asksAboutOlderCopies = false;
		flushSync(); // WebKit can leave the focus in a closed dialog until the dialog is removed
		// What had the focus before can be deleted by now.
		if (document.activeElement === document.body) document.querySelector("h1")?.focus({ preventScroll: true });
	}

	/** A file that is dropped where nothing takes it would replace the page. */
	function ignoreFile(event: DragEvent) {
		if (event.defaultPrevented || !event.dataTransfer?.types.includes("Files")) return;
		event.preventDefault();
		event.dataTransfer.dropEffect = "none";
	}

	// During a swipe back, Safari shows a picture of the page before, which can be from the open journal.
	$effect(() => {
		if (!server.isOpen) return on(window, "wheel", (event) => Math.abs(event.deltaX) > Math.abs(event.deltaY) && event.preventDefault(), { passive: false });
	});
</script>

<svelte:window ondragover={ignoreFile} ondrop={ignoreFile} />

<p class="screen-reader-only" role="status">{server.view === "locked" ? m.locked_title() : ""}</p>
<div class={{ covered: server.isOpen && server.covered }}>
	<Current />
	{#if server.asksAboutOlderCopies}<OlderCopies onclose={closeOlderCopies} />{/if}
</div>

<style>
	/* Unlike display and visibility, opacity keeps the focus. The opacity of its parents does not affect an open dialog. */
	.covered,
	.covered :global(dialog) {
		opacity: 0;
	}
</style>
