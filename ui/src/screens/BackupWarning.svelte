<script lang="ts">
	import Button from "../controls/Button.svelte";
	import Message from "../controls/Message.svelte";
	import { dateAndTime } from "../dates.ts";
	import { errorText, ServerError } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";

	const { onsettings }: { onsettings: () => void } = $props();

	const { overdue, last, problem } = $derived(server.backups ?? {});
	const isIncomplete = $derived(problem === "backup_copy_unusable");
</script>

{#if overdue || isIncomplete}
	<Message kind="warning">
		{#if overdue}<p>{last ? m.backups_overdue({ date: dateAndTime(new Date(last)) }) : m.backups_none()}</p>{/if}
		{#if problem}<p>{errorText(new ServerError(problem))}</p>{/if}
		<div><Button onclick={onsettings}>{m.backups_settings()}</Button></div>
	</Message>
{/if}

<style>
	div {
		margin-top: calc(var(--unit) * 2);
	}
</style>
