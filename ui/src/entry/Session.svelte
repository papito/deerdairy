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
		/** The name of a tag that the writer was typing. */
		startedTag?: string;
		/** What has just happened to the entry. */
		news?: string;
		back?: string;
		tags: Map<string, Tag>;
		withDeleted: Map<string, Tag | DeletedTag>;
		onleave: () => void;
		/** Opens another entry instead, or this one again. */
		onopen: (id: string, news?: string) => void;
		/** The entry was changed elsewhere while this page was hidden, and nothing is unsaved here. */
		onnewer: (entry: Entry, inText: boolean, startedTag: string) => void;
	};

	const { entry, inText, startedTag, news, back, tags, withDeleted, onleave, onopen, onnewer }: Props = $props();

	let editor: Editor;
	let page: HTMLElement;
	let title: HTMLElement;
	let tagField: TagField;
	let copied = $state("");
	let isGone = $state(false); // deleted in another tab
	// svelte-ignore state_referenced_locally
	const writing = new Writing(entry, () => editor.readText(), () => editor.countCharacters());
	const { outOfDate, failure } = $derived(writing);
	let hasDeleted = false; // the writer asked for it, but it may have failed
	let deleteFailure = $state.raw<unknown>();
	const hasWarning = $derived(!entry.deleted && !!(outOfDate || isGone || failure || deleteFailure));
	let warningHeight = $state(0);
	const coveredHeight = $derived(hasWarning ? warningHeight : 0);
	let isBarVisible = $state(true);
	const status = $derived.by(() => {
		if (outOfDate || isGone) return "";
		if (failure) return m.entry_not_saved();
		return { saving: m.entry_saving(), saved: m.entry_saved(), empty: "" }[writing.status];
	});
	const editable = $derived(!server.state.damage && !entry.deleted && !outOfDate && !isGone);
	const written = $derived(entry.created?.slice(0, 10) ?? localDay());

	onMount(() => {
		server.writing = writing;
		if (!inText && !startedTag) title.focus();
		return () => {
			writing.stop();
			if (server.writing === writing) server.writing = undefined;
		};
	});

	/** Makes the browser scroll a control with the focus to where the warning does not cover it. */
	$effect(() => {
		const { style } = document.documentElement;
		style.scrollPaddingTop = `${coveredHeight}px`;
		return () => (style.scrollPaddingTop = "");
	});

	function watch(bar: HTMLElement) {
		const observer = new IntersectionObserver((seen) => (isBarVisible = seen.at(-1)!.intersectionRatio > 0.9), { threshold: [0.9, 1] });
		observer.observe(bar);
		return () => observer.disconnect();
	}

	let wasCovered = false;
	$effect(() => {
		if (!server.covered && wasCovered) void untrack(look);
		wasCovered = server.covered;
	});

	/** Checks whether the entry was deleted, or changed in another tab. */
	async function look() {
		if (writing.status !== "saved" || !editable) return;
		try {
			const now = await server.readEntry(writing.id);
			if (!writing.isSaved) return;
			if (now.deleted) leaveDeleted();
			else if (now.revision !== writing.revision) onnewer(now, page.querySelector(".text")!.contains(document.activeElement), tagField.current());
		} catch (error) {
			if (writing.isSaved && error instanceof ServerError && error.code === "gone") leaveDeleted();
		}
	}

	function leaveDeleted() {
		if (hasDeleted) leaveForGood();
		else isGone = true;
	}

	async function copy() {
		copied = "";
		const text = editor.readText();
		try {
			await copyFormatted(text).catch(() => navigator.clipboard.writeText(text));
			copied = m.entry_copied();
		} catch {
			copied = m.entry_not_copied();
		}
	}

	/** The editor reads the formatting only from HTML. Safari copies HTML as a page would show it, so repeated spaces are lost without `pre-wrap`. */
	async function copyFormatted(text: string) {
		const html = `<div style="white-space: pre-wrap">${editor.readHTML()}</div>`;
		const forms = Object.entries({ "text/html": html, "text/plain": text });
		await navigator.clipboard.write([new ClipboardItem(Object.fromEntries(forms.map(([type, content]) => [type, new Blob([content], { type })])))]);
	}

	function openInstead() {
		writing.markSeen();
		onopen(outOfDate?.kept?.entry ?? writing.id);
	}

	let hasLeft = false;

	/** The entry is not here anymore, so Back in the browser must not lead to it. */
	function leaveForGood() {
		if (hasLeft) return;
		hasLeft = true;
		writing.stop();
		writing.status = "empty";
		if (server.writing === writing) onleave(); // otherwise, the writer has already gone somewhere else
	}

	async function remove() {
		if (!(await writing.mayGoOn())) return;
		deleteFailure = undefined;
		if (writing.status === "empty" || !writing.revision) return leaveForGood();
		hasDeleted = true;
		try {
			await server.deleteEntry(writing.id);
			leaveForGood();
		} catch (error) {
			await look(); // without a clear answer, the entry may have been deleted
			if (!hasLeft) deleteFailure = error;
		}
	}
</script>

<article bind:this={page}>
	<div class="bar" {@attach watch}>
		<Button look="quiet" icon="back" aria-label={back && m.back_to({ place: back })} onclick={onleave}>
			{#if back}<span translate="no">{back}</span>{:else}{m.back()}{/if}
		</Button>
		<span class="soft">{isBarVisible || !editable ? status : ""}</span>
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
	{:else if hasWarning}
		<div class="warning" bind:offsetHeight={warningHeight}>
			<Message kind="warning">
				{#if outOfDate}
					<p>{outOfDate.kept?.pastVersion ? m.out_of_date_version() : outOfDate.kept ? m.out_of_date_deleted() : m.out_of_date_nothing()}</p>
					<div class="actions">
						<Button onclick={openInstead}>{outOfDate.kept && !outOfDate.kept.pastVersion ? m.out_of_date_open_new() : m.out_of_date_load()}</Button>
						{@render copying()}
					</div>
				{:else if isGone}
					<p>{m.entry_gone()}</p>
					<div class="actions">{@render copying()}</div>
				{:else if failure}
					<p><strong>{m.entry_failed()}</strong> {["interrupted", "internal"].includes(failure.code) ? m.entry_keeps_trying() : errorText(failure)}</p>
					<div class="actions">{@render copying()}</div>
				{:else}
					<p><strong>{m.entry_not_deleted()}</strong> {errorText(deleteFailure)}</p>
				{/if}
			</Message>
		</div>
	{/if}

	<header>
		<h1 tabindex="-1" bind:this={title}>
			<EntryDate date={writing.date} {editable} onchange={(date) => writing.changeDate(date)} />
		</h1>
		{#if written !== writing.date}<p class="soft">{m.entry_written({ date: day(written) })}</p>{/if}
		<TagField {writing} tags={[...tags.values()]} {editable} started={startedTag} bind:this={tagField!} />
	</header>

	<Editor
		text={entry.text ?? ""}
		{editable}
		spellcheck={server.settings?.spellChecker}
		autofocus={inText}
		status={isBarVisible ? undefined : status}
		{coveredHeight}
		onchange={() => {
			writing.changeText();
			deleteFailure = undefined;
		}}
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

	/* It stays in the window, but leaves room for the text. */
	.warning {
		position: sticky;
		top: 0;
		z-index: 2;
		max-height: 50dvh;
		overflow-y: auto;
		background: var(--page);
	}

	/* The buttons stay in reach if the warning is too long for a small window. */
	.warning .actions {
		position: sticky;
		bottom: 0;
		margin-block: 0 calc(var(--unit) * -2);
		padding-block: calc(var(--unit) * 2);
		background: var(--danger-soft);
	}

	.warning ~ :global(.editor [role="toolbar"]) {
		position: static;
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
