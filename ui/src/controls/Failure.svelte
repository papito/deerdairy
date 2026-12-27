<script lang="ts">
	import { errorText, ServerError } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import Button from "./Button.svelte";
	import Message from "./Message.svelte";

	const { error, onwithout }: { error: unknown; /** Tries again without the attachments that cannot be read. */ onwithout: () => void } = $props();
</script>

<Message kind="warning">
	{errorText(error)}
	{#if error instanceof ServerError && error.code === "backup_attachments_unreadable"}
		<p>{m.damage_unreadable_text()}</p>
		<Button onclick={onwithout}>{m.damage_unreadable_continue()}</Button>
	{/if}
</Message>

<style>
	p {
		margin-block: calc(var(--unit) * 2);
	}
</style>
