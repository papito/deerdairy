<script lang="ts">
	import { onMount, untrack } from "svelte";
	import Button from "../controls/Button.svelte";
	import Dialog from "../controls/Dialog.svelte";
	import Message from "../controls/Message.svelte";
	import { day, localDay } from "../dates.ts";
	import Editor from "../editor/Editor.svelte";
	import { errorText, ServerError } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import { type Entry, server, type Tag } from "../server.svelte.ts";
	import { Writing } from "../writing.svelte.ts";
	import EntryDate from "./EntryDate.svelte";
	import TagField from "./TagField.svelte";

	type Props = {
		entry: Pick<Entry, "date"> & Partial<Entry>;
		/** Starts with the cursor in the text. */
		inText: boolean;
		back: string;
		onleave: () => void;
		/** Opens another entry instead, or this one again. */
		onopen: (id: string) => void;
		/** The entry was changed elsewhere while this page was hidden, and nothing is unsaved here. */
		onnewer: (entry: Entry, inText: boolean) => void;
	};

	const { entry, inText, back, onleave, onopen, onnewer }: Props = $props();

	let editor: Editor;
	let page: HTMLElement;
	let title: HTMLElement;
	let tags = $state.raw<Tag[]>([]);
	let copied = $state("");
	let isGone = $state(false); // deleted in another tab
	// svelte-ignore state_referenced_locally
	const writing = new Writing(entry, () => editor.readText(), () => editor.countCharacters());
	const { outOfDate, failure } = $derived(writing);
	const editable = $derived(!server.state.damage && !entry.deleted && !outOfDate && !isGone);
	const written = $derived(entry.created?.slice(0, 10) ?? localDay());

	onMount(() => {
		server.writing = writing;
		void loadTags();
		if (!inText) title.focus();
		return () => {
			writing.stop();
			if (server.writing === writing) server.writing = undefined;
		};
	});

	async function loadTags() {
		tags = await server.tags().catch(() => tags);
	}

	const unknownTags = $derived(writing.tags.filter((id) => !tags.some((tag) => tag.id === id)).join());
	$effect(() => {
		if (unknownTags) void untrack(loadTags); // one that was made just now, here or in another tab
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

	/** The writer has seen this, so the app must not mention it again. */
	function tellKept() {
		if (outOfDate?.kept) void server.toldAboutKept([outOfDate.kept]).catch(() => {});
	}

	async function leave() {
		if (!(await writing.mayLeave())) return;
		tellKept();
		onleave();
	}

	function openInstead() {
		tellKept();
		onopen(outOfDate?.kept?.entry ?? writing.id);
	}

	async function remove() {
		if (!(await writing.mayLeave())) return;
		try {
			if (writing.status !== "empty" && writing.revision) await server.deleteEntry(writing.id);
			onleave();
		} catch (error) {
			writing.failure = error as ServerError;
		}
	}
</script>

<article bind:this={page}>
	<div class="bar">
		<Button look="quiet" icon="back" onclick={leave}>{back}</Button>
		<span class="soft">
			{#if outOfDate || isGone}{""}{:else if failure}{m.entry_not_saved()}{:else if writing.status === "saving"}{m.entry_saving()}{:else if writing.status === "saved"}{m.entry_saved()}{/if}
		</span>
		{#if editable}<Button look="quiet" icon="bin" label={m.entry_delete()} onclick={remove} />{/if}
	</div>

	{#if outOfDate}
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
		<TagField {writing} {tags} {editable} />
	</header>

	<Editor text={entry.text ?? ""} {editable} autofocus={inText} onchange={() => writing.changeText()} onescape={() => title.focus()} bind:this={editor!} />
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
		font-size: var(--heading-2-size);
		font-weight: 650;
		line-height: 1.2;
	}
</style>
