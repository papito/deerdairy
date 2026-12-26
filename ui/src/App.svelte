<script lang="ts">
	import { on } from "svelte/events";
	import { m } from "./paraglide/messages.js";
	import Gone from "./screens/Gone.svelte";
	import Locked from "./screens/Locked.svelte";
	import NewPassphrase from "./screens/NewPassphrase.svelte";
	import NoSession from "./screens/NoSession.svelte";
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

	// During a swipe back, Safari shows a picture of the page before, which can be from the open journal.
	$effect(() => {
		if (!server.isOpen) return on(window, "wheel", (event) => Math.abs(event.deltaX) > Math.abs(event.deltaY) && event.preventDefault(), { passive: false });
	});
</script>

<p class="screen-reader-only" role="status">{server.view === "locked" ? m.locked_title() : ""}</p>
<div class={{ covered: server.isOpen && server.covered }}>
	<Current />
</div>

<style>
	/* Unlike display and visibility, opacity keeps the focus. The opacity of its parents does not affect an open dialog. */
	.covered,
	.covered :global(dialog) {
		opacity: 0;
	}
</style>
