<script lang="ts">
	import Button from "../controls/Button.svelte";
	import Message from "../controls/Message.svelte";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";
</script>

{#if server.repaired}
	<Message>
		<p><strong>{m.damage_repaired_title()}</strong></p>
		{#if server.repaired.summary}<p>{m.damage_summary()}</p>{/if}
		<p>{m.damage_repaired_text({ forgot: m.locked_forgot(), aside: m.setup_aside() })}</p>
		<div><Button onclick={() => (server.repaired = undefined)}>{m.close()}</Button></div>
	</Message>
{/if}

<style>
	div {
		margin-top: calc(var(--unit) * 2);
	}
</style>
