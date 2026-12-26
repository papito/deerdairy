<script lang="ts">
	import { onMount, untrack } from "svelte";
	import DeletedEntryButtons from "../browse/DeletedEntryButtons.svelte";
	import { timeLeft } from "../clock.svelte.ts";
	import Button from "../controls/Button.svelte";
	import Dialog from "../controls/Dialog.svelte";
	import Message from "../controls/Message.svelte";
	import { day, localDay } from "../dates.ts";
	import Editor from "../editor/Editor.svelte";
	import { errorText, ServerError } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import { type DeletedTag, type Entry, server, type Tag } from "../server.svelte.ts";
	import { Writing } from "../writing.svelte.ts";
	import EntryDate from "./EntryDate.svelte";
	import PastVersions from "./PastVersions.svelte";
	import TagField from "./TagField.svelte";

	type Props = {
		entry: Pick<Entry, "date"> & Partial<Entry>;
		/** Starts with the cursor in the text. */
		inText: boolean;
		/** What has just happened to the entry. */
		news?: string;
		back?: string;
		tags: Map<string, Tag>;
		withDeleted: Map<string, Tag | DeletedTag>;
		onleave: () => void;
		/** Opens another entry instead, or this one again. */
		onopen: (id: string, news?: string) => void;
		/** The entry was changed elsewhere while this page was hidden, and nothing is unsaved here. */
		onnewer: (entry: Entry, inText: boolean) => void;
	};

	const { entry, inText, news, back, tags, withDeleted, onleave, onopen, onnewer }: Props = $props();

	let editor: Editor;
	let page: HTMLElement;
	let title: HTMLElement;
	let copied = $state("");
	let isGone = $state(false); // deleted in another tab
	// svelte-ignore state_referenced_locally
	const writing = new Writing(entry, () => editor.readText(), () => editor.countCharacters());
	const { outOfDate, failure } = $derived(writing);
	const editable = $derived(!server.state.damage && !entry.deleted && !outOfDate && !isGone);
	const written = $derived(entry.created?.slice(0, 10) ?? localDay());

	onMount(() => {
		server.writing = writing;
		if (!inText) title.focus();
		return () => {
			writing.stop();
			if (server.writing === writing) server.writing = undefined;
		};
	});

	let wasCovered = false;
	$effect(() => {
		if (!server.covered && wasCovered) void untrack(look);
		wasCovered = server.covered;
	});

	/** When the page is shown again, checks whether the entry was changed in another tab. */
	async function look() {
		if (writing.status !== "saved" || !editable) return;
		try {
			const now = await server.readEntry(writing.id);
			if (!writing.isSaved) return;
			if (now.deleted) isGone = true;
			else if (now.revision !== writing.revision) onnewer(now, page.querySelector(".text")!.contains(document.activeElement));
		} catch (error) {
			if (writing.isSaved && error instanceof ServerError && error.code === "gone") isGone = true;
		}
	}

	async function copy() {
		copied = "";
		try {
			await navigator.clipboard.writeText(editor.readText());
			copied = m.entry_copied();
		} catch {
			copied = m.entry_not_copied();
		}
	}

	function openInstead() {
		writing.markSeen();
		onopen(outOfDate?.kept?.entry ?? writing.id);
	}

	/** The entry is not here anymore, so Back in the browser must not lead to it. */
	function leaveForGood() {
		writing.stop();
		writing.status = "empty";
		if (server.writing === writing) onleave(); // otherwise, the writer has already gone somewhere else
	}

	async function remove() {
		if (!(await writing.mayGoOn())) return;
		try {
			if (writing.status !== "empty" && writing.revision) await server.deleteEntry(writing.id);
			leaveForGood();
		} catch (error) {
			writing.failure = error as ServerError;
		}
	}
</script>

<article bind:this={page}>
	<div class="bar">
		<Button look="quiet" icon="back" aria-label={back && m.back_to({ place: back })} onclick={onleave}>
			{#if back}<span translate="no">{back}</span>{:else}{m.back()}{/if}
		</Button>
		<span class="soft">
			{#if outOfDate || isGone}{""}{:else if failure}{m.entry_not_saved()}{:else if writing.status === "saving"}{m.entry_saving()}{:else if writing.status === "saved"}{m.entry_saved()}{/if}
		</span>
		{#if editable}<Button look="quiet" icon="bin" label={m.entry_delete()} onclick={remove} />{/if}
	</div>

	{#if news}<Message>{news}</Message>{/if}
	{#if entry.deleted}
		{const neededTag = $derived(withDeleted.get(entry.neededTag ?? ""))}
		<Message>
			<p>{m.entry_deleted()}</p>
			{#if neededTag}<p>{m.entry_deleted_tag({ name: neededTag.name })}</p>{/if}
			<p class="soft">{timeLeft(entry.until!)}</p>
			{#if !server.state.damage}
				<div class="actions">
					<DeletedEntryButtons
						entry={{ id: writing.id, deleted: entry.deleted, neededTag: entry.neededTag }}
						onrestored={() => onopen(writing.id, m.restored_entry({ date: day(entry.date) }))}
						ongone={leaveForGood}
					/>
				</div>
			{/if}
		</Message>
	{:else if outOfDate}
		<Message kind="warning">
			<p>{outOfDate.kept?.pastVersion ? m.out_of_date_version() : outOfDate.kept ? m.out_of_date_deleted() : m.out_of_date_nothing()}</p>
			<div class="actions">
				<Button onclick={openInstead}>{outOfDate.kept && !outOfDate.kept.pastVersion ? m.out_of_date_open_new() : m.out_of_date_load()}</Button>
				{@render copying()}
			</div>
		</Message>
	{:else if isGone}
		<Message kind="warning">
			<p>{m.entry_gone()}</p>
			<div class="actions">{@render copying()}</div>
		</Message>
	{:else if failure}
		<Message kind="warning">
			<p><strong>{m.entry_failed()}</strong> {["interrupted", "internal"].includes(failure.code) ? m.entry_keeps_trying() : errorText(failure)}</p>
			<div class="actions">{@render copying()}</div>
		</Message>
	{/if}

	<header>
		<h1 tabindex="-1" bind:this={title}>
			<EntryDate date={writing.date} {editable} onchange={(date) => writing.changeDate(date)} />
		</h1>
		{#if written !== writing.date}<p class="soft">{m.entry_written({ date: day(written) })}</p>{/if}
		<TagField {writing} tags={[...tags.values()]} {editable} />
	</header>

	<Editor
		text={entry.text ?? ""}
		{editable}
		spellcheck={server.settings?.spellChecker}
		autofocus={inText}
		onchange={() => writing.changeText()}
		onescape={() => title.focus()}
		bind:this={editor!}
	/>
	<PastVersions
		{writing}
		canChange={!server.state.damage && !entry.deleted && !isGone}
		tags={withDeleted}
		onrestored={() => onopen(writing.id, m.version_restored())}
		oncleared={() => title.focus()}
	/>
</article>

{#snippet copying()}
	<Button onclick={copy}>{m.entry_copy()}</Button>
	<span role="status">{copied}</span>
{/snippet}

{#if writing.question}
	<Dialog title={m.leave_title()} onclose={() => writing.question?.(false)}>
		<p>{m.leave_text()}</p>
		{#snippet actions(close)}
			{@render copying()}
			<Button look="danger" onclick={() => writing.question?.(true)}>{m.leave_confirm()}</Button>
			<Button look="primary" onclick={close}>{m.leave_stay()}</Button>
		{/snippet}
	</Dialog>
{/if}

<style>
	article,
	header {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
	}

	/* The width is in characters of the text. */
	article {
		max-width: var(--writing-width);
		font-size: var(--writing-size);
		gap: calc(var(--unit) * 5);
	}

	article > :global(*) {
		font-size: var(--text-size);
	}

	header {
		gap: calc(var(--unit) * 2);
	}

	.bar,
	.actions {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: calc(var(--unit) * 2);
	}

	.actions {
		margin-top: calc(var(--unit) * 2);
	}

	.bar > :global(:first-child) {
		margin-inline: calc(var(--unit) * -3) auto;
	}

	.bar .soft {
		font-size: var(--small-size);
	}

	h1 {
		outline: none;
		font-size: var(--title-size);
		font-weight: 650;
		line-height: 1.2;
	}
</style>
