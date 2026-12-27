<script lang="ts">
	import Button from "../controls/Button.svelte";
	import { errorText, ServerError } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";
	import OtherJournals from "./OtherJournals.svelte";
	import Screen from "./Screen.svelte";
</script>

<OtherJournals>
	{#snippet children(buttons)}
		<!-- After another try with the same result, the focus moves to the title again, so that a screen reader says it. -->
		{#key server.state}
			<Screen title={m.problem_title()}>
				<p>{errorText(new ServerError(server.state.problem ?? "", server.state))}</p>
				<Button look="primary" onclick={() => server.refresh()}>{m.try_again()}</Button>
				{@render buttons()}
				<Button look="quiet" onclick={() => server.quit()}>{m.quit()}</Button>
			</Screen>
		{/key}
	{/snippet}
</OtherJournals>
