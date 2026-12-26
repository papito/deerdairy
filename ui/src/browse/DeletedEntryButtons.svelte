<script lang="ts">
	import Button from "../controls/Button.svelte";
	import Confirm from "../controls/Confirm.svelte";
	import Message from "../controls/Message.svelte";
	import { errorText } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import { type DeletedEntry, server, type TagToRestore } from "../server.svelte.ts";
	import ConfirmForGood from "./ConfirmForGood.svelte";
	import RestoredTag from "./RestoredTag.svelte";

	type Props = {
		entry: Pick<DeletedEntry, "id" | "deleted" | "neededTag">;
		/** What a screen reader calls the entry, if there are several. */
		name?: string;
		onrestored: () => void;
		/** The entry was deleted for good. */
		ongone: () => void;
	};

	/** The buttons for an entry in Recently deleted, and their questions. */
	const { entry, name, onrestored, ongone }: Props = $props();

	let question = $state.raw<{ restores: TagToRestore } | { deletes: number }>();
	let failure = $state("");

	async function run(action: () => Promise<void>) {
		failure = "";
		try {
			await action();
		} catch (error) {
			failure = errorText(error);
		}
	}

	async function restore() {
		await server.restoreEntry(entry.id);
		onrestored();
	}

	async function askToRestore() {
		const restores = entry.neededTag && (await server.findDeletedTag(entry.neededTag));
		if (restores) question = { restores };
		else await restore();
	}

	async function askToDelete() {
		question = { deletes: (await server.pastVersions(entry.id)).length };
	}

	async function deleteForGood() {
		await server.deleteEntryForGood(entry.id);
		ongone();
	}

	const close = () => (question = undefined);
	const label = (action: string) => (name ? m.action_on({ action, name }) : undefined);
</script>

<div class="buttons">
	<Button aria-label={label(m.restore())} onclick={() => run(askToRestore)}>{m.restore()}</Button>
	<Button look="danger" aria-label={label(m.delete_for_good())} onclick={() => run(askToDelete)}>{m.delete_for_good()}</Button>
</div>
{#if failure}<Message kind="warning">{failure}</Message>{/if}

{#if question && "restores" in question}
	{const { restores } = $derived(question)}
	<Confirm title={m.restore_entry_title()} action={m.restore()} onconfirm={restore} onclose={close}>
		<p>{m.restore_needs_tag({ name: restores.tag.name })}</p>
		<RestoredTag {...restores} entryDeleted={entry.deleted} />
	</Confirm>
{:else if question}
	<ConfirmForGood title={m.delete_entry_title()} onconfirm={deleteForGood} onclose={close}>
		<p>{m.delete_final()}</p>
		{#if question.deletes}<p>{m.delete_past_versions({ number: question.deletes })}</p>{/if}
	</ConfirmForGood>
{/if}

<style>
	.buttons {
		position: relative; /* above the button that covers the card */
		display: flex;
		flex-wrap: wrap;
		gap: calc(var(--unit) * 2);
	}
</style>
