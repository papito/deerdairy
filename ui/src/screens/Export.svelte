<script lang="ts">
	import { onDestroy } from "svelte";
	import Button from "../controls/Button.svelte";
	import Field from "../controls/Field.svelte";
	import Message from "../controls/Message.svelte";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";
	import Form from "./Form.svelte";
	import Result from "./Result.svelte";
	import Screen from "./Screen.svelte";

	const { onback }: { onback: () => void } = $props();

	let folder = $state("");
	let exported = $state.raw<Awaited<ReturnType<typeof server.exportJournal>>>();
	let running = $state.raw<AbortController>();
	let wasStopped = $state(false);

	async function exportJournal() {
		const { signal } = (running = new AbortController());
		wasStopped = false;
		try {
			exported = await server.exportJournal(folder, signal);
		} catch (error) {
			if (!signal.aborted) throw error;
			wasStopped = true;
		} finally {
			running = undefined;
		}
	}

	onDestroy(() => running?.abort());
</script>

{#if exported}
	<Result title={m.export_done_title()} ondone={onback}>
		<p>{m.export_done_text()} <span translate="no">{exported.folder}</span></p>
		{#if exported.attachmentsMissing}<Message kind="warning">{m.export_attachments_missing()}</Message>{/if}
		<Message kind="warning">{m.export_warning_plain()}</Message>
	</Result>
{:else}
	<Screen title={m.export_title()} focusTitle>
		<p>{m.export_text()}</p>
		<Message kind="warning">
			<ul>
				<li>{m.export_warning_plain()}</li>
				<li>{m.export_warning_location()}</li>
				<li>{m.export_warning_synced()}</li>
			</ul>
		</Message>
		<p>{m.export_left_out()}</p>
		{#if server.state.damage}<p>{m.export_damage()}</p>{/if}
		<Form action={m.export()} working={m.export_working()} onsubmit={exportJournal}>
			{#snippet fields(errorOf)}
				<Field label={m.export_folder()} required hint={m.export_folder_hint()} error={errorOf("folder")} bind:value={folder} />
			{/snippet}
		</Form>
		{#if running}<Button onclick={() => running?.abort()}>{m.export_stop()}</Button>{/if}
		{#if wasStopped}<Message>{m.export_stopped()}</Message>{/if}
		<Button look="quiet" onclick={onback}>{m.back()}</Button>
	</Screen>
{/if}
