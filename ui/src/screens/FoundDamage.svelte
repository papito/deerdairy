<script lang="ts">
	import Button from "../controls/Button.svelte";
	import Message from "../controls/Message.svelte";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";

	const { database, attachments } = $derived(server.check ?? {});
</script>

{#if !server.state.damage && (database || attachments)}
	<Message kind="warning">
		<p><strong>{m.check_found_title()}</strong></p>
		{#if database}<p>{m.check_found_database()}</p>{/if}
		{#if attachments}<p>{m.damage_attachments({ number: attachments })}</p>{/if}
		<p>{m.check_found_text()}</p>
		<div><Button onclick={() => server.lock()}>{m.check_found_lock()}</Button></div>
	</Message>
{/if}

<style>
	div {
		margin-top: calc(var(--unit) * 2);
	}
</style>
