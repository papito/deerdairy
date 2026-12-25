<script lang="ts">
	import Button from "../controls/Button.svelte";
	import Field from "../controls/Field.svelte";
	import Message from "../controls/Message.svelte";
	import { errorText } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";

	type Props = { passphrase: string; repeated: string; errorOf: (field: string) => string };

	let { passphrase = $bindable(), repeated = $bindable(), errorOf }: Props = $props();

	let shown = $state(false);
	let suggested = $state("");
	let failure = $state("");

	async function suggest() {
		failure = "";
		try {
			passphrase = suggested = await server.suggestPassphrase();
			repeated = "";
			shown = true;
		} catch (error) {
			failure = errorText(error);
		}
	}
</script>

<Field
	label={m.passphrase_new()}
	type="password"
	required
	hint={m.passphrase_new_hint()}
	error={errorOf("new")}
	bind:shown
	bind:value={passphrase}
/>
<Button onclick={suggest}>{m.passphrase_suggest()}</Button>
{#if failure}<Message kind="warning">{failure}</Message>{/if}
<div role="status">
	{#if shown && suggested && passphrase === suggested}
		<strong translate="no">{suggested}</strong>
		<p>{m.passphrase_suggested()}</p>
	{/if}
</div>
<Field label={m.passphrase_repeat()} type="password" required noButton error={errorOf("repeated")} {shown} bind:value={repeated} />

<style>
	div {
		display: grid;
		gap: calc(var(--unit) * 2);
	}

	div:not(:has(*)) {
		display: none;
	}
</style>
