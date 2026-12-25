<script lang="ts">
	import Button from "../controls/Button.svelte";
	import { errorText, ServerError } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";
	import Screen from "./Screen.svelte";
</script>

<Screen title={m.problem_title()}>
	<p>{errorText(new ServerError(server.problem))}</p>
	{#if server.needsApp}<p>{m.problem_needs_app({ version: server.needsApp })}</p>{/if}
	<Button look="quiet" onclick={() => server.quit()}>{m.quit()}</Button>
</Screen>
