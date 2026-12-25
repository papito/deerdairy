<script lang="ts">
	import Button from "../controls/Button.svelte";
	import Field from "../controls/Field.svelte";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";
	import Form from "./Form.svelte";
	import OtherJournals from "./OtherJournals.svelte";
	import Screen from "./Screen.svelte";

	let forgotten = $state(false);
	let passphrase = $state("");
	let recoveryKey = $state("");

	function show(whenForgotten: boolean) {
		forgotten = whenForgotten;
		passphrase = recoveryKey = "";
	}
</script>

{#if !forgotten}
	<Screen title={m.locked_title()}>
		<Form action={m.locked_unlock()} tries onsubmit={() => server.unlock({ passphrase })}>
			{#snippet fields(errorOf)}
				<Field label={m.passphrase()} type="password" required error={errorOf("secret")} bind:value={passphrase} />
			{/snippet}
		</Form>
		<Button look="quiet" onclick={() => show(true)}>{m.locked_forgot()}</Button>
		<Button look="quiet" onclick={() => server.quit()}>{m.quit()}</Button>
	</Screen>
{:else}
	<OtherJournals>
		{#snippet children(buttons)}
			<Screen title={m.locked_forgot()}>
				<Form action={m.locked_unlock()} tries onsubmit={() => server.unlock({ recoveryKey })}>
					{#snippet fields(errorOf)}
						<Field label={m.key()} required hint={m.key_hint()} error={errorOf("secret")} bind:value={recoveryKey} />
					{/snippet}
				</Form>
				<h2>{m.forgot_lost_title()}</h2>
				<p>{m.forgot_lost_text()}</p>
				{@render buttons()}
				<Button look="quiet" onclick={() => show(false)}>{m.back()}</Button>
			</Screen>
		{/snippet}
	</OtherJournals>
{/if}
