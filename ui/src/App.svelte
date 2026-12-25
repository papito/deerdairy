<script lang="ts">
	import { m } from "./paraglide/messages.js";
	import Gone from "./screens/Gone.svelte";
	import Locked from "./screens/Locked.svelte";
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
		problem: Problem,
		gone: Gone,
	};
	const Current = $derived(screens[server.view]);
</script>

<p class="screen-reader-only" role="status">{server.view === "locked" ? m.locked_title() : ""}</p>
<div class={{ covered: server.view === "open" && server.covered }}>
	<Current />
</div>

<style>
	/* Unlike display and visibility, opacity keeps the focus. */
	.covered {
		opacity: 0;
	}
</style>
