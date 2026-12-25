<script lang="ts">
	import Message from "../controls/Message.svelte";
	import { m } from "../paraglide/messages.js";
	import type { State } from "../server.svelte.ts";

	const { damage }: { damage: NonNullable<State["damage"]> } = $props();
</script>

<Message kind="warning">
	<strong>{m.damage_title()}</strong>
	<ul>
		{#if damage.items}<li>{m.damage_items({ number: damage.items })}</li>{/if}
		{#if damage.attachments}<li>{m.damage_attachments({ number: damage.attachments })}</li>{/if}
		{#if damage.structure}<li>{m.damage_structure()}</li>{/if}
	</ul>
	<p>{m.damage_read_only()}</p>
</Message>

<style>
	ul {
		margin-block: var(--unit) calc(var(--unit) * 2);
	}
</style>
