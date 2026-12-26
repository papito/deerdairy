<script lang="ts">
	import { onMount } from "svelte";
	import Button from "../controls/Button.svelte";
	import Confirm from "../controls/Confirm.svelte";
	import Message from "../controls/Message.svelte";
	import { errorText } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import { type OlderCopies, server } from "../server.svelte.ts";

	/** The question before older backups and copies are deleted, and then the result. */
	const { onclose }: { onclose: () => void } = $props();

	let older = $state.raw<OlderCopies>();
	let failure = $state("");
	let isDone = $state(false);
	const isEmpty = $derived(older?.backups === 0 && older.setAside === 0);

	async function count() {
		failure = "";
		try {
			older = await server.olderCopies();
		} catch (error) {
			older = undefined;
			failure = errorText(error);
		}
	}

	async function deleteOlder() {
		try {
			await server.deleteOlderCopies();
		} catch (error) {
			await count();
			throw error;
		}
		isDone = true;
	}

	onMount(count);
</script>

{#if isDone}
	<Confirm title={m.older_done_title()} onconfirm={async () => {}} {onclose}><p>{m.older_done_text()}</p></Confirm>
{:else}
	<Confirm title={m.older_title()} action={older && !isEmpty ? m.older_delete() : undefined} look="danger" onconfirm={deleteOlder} {onclose}>
		{#if failure}
			<Message kind="warning">{failure}</Message>
			<div><Button onclick={count}>{m.try_again()}</Button></div>
		{:else if !older}
			<p class="soft">{m.working()}</p>
		{:else if isEmpty}
			<p>{m.older_none()}</p>
		{:else}
			<div>
				<p>{m.older_text()}</p>
				<ul>
					{#if older.backups}<li>{m.older_backups({ number: older.backups })}</li>{/if}
					{#if older.setAside}<li>{m.older_set_aside({ number: older.setAside })}</li>{/if}
				</ul>
			</div>
			{#if older.setAside}<Message kind="warning">{m.older_set_aside_text()}</Message>{/if}
			<p>{m.delete_final()}</p>
			<p class="soft">{m.older_elsewhere()}</p>
		{/if}
		{#if older?.unidentified}
			<p>{m.older_unidentified({ number: older.unidentified })} <span translate="no">{older.asideFolder}</span></p>
		{/if}
	</Confirm>
{/if}
