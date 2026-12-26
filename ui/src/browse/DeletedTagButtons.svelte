<script lang="ts">
	import Button from "../controls/Button.svelte";
	import Confirm from "../controls/Confirm.svelte";
	import Message from "../controls/Message.svelte";
	import { errorText, ServerError } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import { type DeletedTag, server, type TagToRestore } from "../server.svelte.ts";
	import ConfirmForGood from "./ConfirmForGood.svelte";
	import RestoredTag from "./RestoredTag.svelte";

	/** The buttons for a tag in Recently deleted, and their questions. */
	const { tag, onrestored }: { tag: DeletedTag; onrestored: (name: string) => void } = $props();

	let question = $state.raw<TagToRestore & { deletes: boolean }>();
	let failure = $state("");

	async function ask(deletes: boolean) {
		failure = "";
		try {
			const found = await server.findDeletedTag(tag.id);
			if (!found) throw new ServerError("gone");
			question = { ...found, deletes };
		} catch (error) {
			failure = errorText(error);
		}
	}

	async function restore() {
		const { name } = question!.replacement ?? tag;
		await server.restoreTag(tag.id);
		onrestored(name);
	}

	const close = () => (question = undefined);
</script>

<div class="buttons">
	<Button aria-label={m.action_on({ action: m.restore(), name: tag.name })} onclick={() => ask(false)}>{m.restore()}</Button>
	<Button look="danger" aria-label={m.action_on({ action: m.delete_for_good(), name: tag.name })} onclick={() => ask(true)}>{m.delete_for_good()}</Button>
</div>
{#if failure}<Message kind="warning">{failure}</Message>{/if}

{#if question?.deletes}
	<ConfirmForGood title={m.delete_tag_title({ name: tag.name })} onconfirm={() => server.deleteTagForGood(tag.id)} onclose={close}>
		<p>{m.delete_final()}</p>
		{#if question.tag.entriesGone}<p>{m.delete_tag_entries({ number: question.tag.entriesGone })}</p>{/if}
		{#if question.tag.pastVersionsGone}<p>{m.delete_past_versions({ number: question.tag.pastVersionsGone })}</p>{/if}
	</ConfirmForGood>
{:else if question}
	<Confirm title={m.restore_tag_title({ name: tag.name })} action={m.restore()} onconfirm={restore} onclose={close}>
		{#if !question.tag.entries && !question.replacement}<p>{m.restore_tag_unused()}</p>{/if}
		<RestoredTag tag={question.tag} replacement={question.replacement} />
	</Confirm>
{/if}

<style>
	.buttons {
		display: flex;
		flex-wrap: wrap;
		gap: calc(var(--unit) * 2);
	}
</style>
