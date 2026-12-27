<script lang="ts">
	import { onMount, tick, untrack } from "svelte";
	import { shownName } from "../attachments.ts";
	import DeletedEntryButtons from "../browse/DeletedEntryButtons.svelte";
	import { timeLeft } from "../clock.svelte.ts";
	import Button from "../controls/Button.svelte";
	import Dialog from "../controls/Dialog.svelte";
	import Message from "../controls/Message.svelte";
	import { day, localDay } from "../dates.ts";
	import Editor from "../editor/Editor.svelte";
	import { errorText, isUnsure } from "../errors.ts";
	import LargeImage from "../images/LargeImage.svelte";
	import { m } from "../paraglide/messages.js";
	import { type DeletedTag, type Entry, server, type Tag } from "../server.svelte.ts";
	import { filesIn, type Place } from "../uploads.svelte.ts";
	import { Writing } from "../writing.svelte.ts";
	import Attachments from "./Attachments.svelte";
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
	// svelte-ignore state_referenced_locally
	const writing = new Writing(entry, {
		readText: () => editor.readText(),
		countCharacters: () => editor.countCharacters(),
		confirmTag: () => tagField.confirm(),
		onnewer: (now) => onnewer(now, page.querySelector(".text")!.contains(document.activeElement), tagField.current()),
		onleave: () => onleave(),
	});
	const { problem, isEditable: editable } = $derived(writing);
	let warningHeight = $state(0);
	const coveredHeight = $derived(problem ? warningHeight : 0);
	let isBarVisible = $state(true);
	const status = $derived.by(() => {
		if (problem?.kind === "out_of_date" || problem?.kind === "gone") return "";
		if (problem?.kind === "not_saved") return m.entry_not_saved();
		return { saving: m.entry_saving(), saved: m.entry_saved(), empty: "" }[writing.status];
	});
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
		if (!server.covered && wasCovered) void untrack(() => writing.look());
		wasCovered = server.covered;
	});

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

	let enlarged = $state<number | string>();

	async function moveBelow(index: number) {
		const { id } = writing.inText[index]!;
		editor.takeImage(index);
		writing.putBelow(id);
		await tick();
		page.querySelector<HTMLElement>(`[data-file="${id}"] button`)?.focus();
	}

	let isDropping = $state(false);
	/** Browsers offer an image that is dragged from this page as a file too. */
	let isOwnDrag = false;

	const canDrop = ({ dataTransfer, target }: DragEvent) => editable && !isOwnDrag && !!dataTransfer?.types.includes("Files") && !(target as Element).closest("dialog");

	function dragOver(event: DragEvent) {
		if (!canDrop(event)) return;
		event.preventDefault();
		event.dataTransfer!.dropEffect = "copy";
		isDropping = true;
	}

	function drop(event: DragEvent) {
		isDropping = false;
		if (event.defaultPrevented || !canDrop(event)) return;
		event.preventDefault();
		addFiles(event.dataTransfer!);
	}

	const addFiles = (data: DataTransfer, place?: Place) => writing.uploads.add(filesIn(data).map((file) => ({ ...file, place })));

	async function openInstead(id = writing.id) {
		if (await writing.mayGoOn()) onopen(id);
	}
</script>

<svelte:window ondragstart={() => (isOwnDrag = true)} ondragend={() => (isOwnDrag = false)} ondrop={() => (isOwnDrag = false)} />

<article
	class={{ dropping: isDropping }}
	ondragover={dragOver}
	ondragleave={({ relatedTarget }) => page.contains(relatedTarget as Node | null) || (isDropping = false)}
	ondrop={drop}
	bind:this={page}
>
	<div class="bar" {@attach watch}>
		<Button look="quiet" icon="back" aria-label={back && m.back_to({ place: back })} onclick={onleave}>
			{#if back}<span translate="no">{back}</span>{:else}{m.back()}{/if}
		</Button>
		<span class="soft">{isBarVisible || !editable ? status : ""}</span>
		{#if editable}<Button look="quiet" icon="bin" label={m.entry_delete()} onclick={() => writing.remove()} />{/if}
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
						ongone={() => writing.leaveForGood()}
					/>
				</div>
			{/if}
		</Message>
	{:else if problem}
		<div class="warning" bind:offsetHeight={warningHeight}>
			<Message kind="warning">
				{#if problem.kind === "out_of_date"}
					<p>{problem.kept?.pastVersion ? m.out_of_date_version() : problem.kept ? m.out_of_date_deleted() : m.out_of_date_nothing()}</p>
					<div class="actions">
						<Button onclick={() => openInstead(problem.kept?.entry)}>{problem.kept && !problem.kept.pastVersion ? m.out_of_date_open_new() : m.out_of_date_load()}</Button>
						{@render copying()}
					</div>
				{:else if problem.kind === "gone"}
					<p>{m.entry_gone()}</p>
					<div class="actions">{@render copying()}</div>
				{:else if problem.kind === "not_saved"}
					<p><strong>{m.entry_failed()}</strong> {isUnsure(problem.error) ? m.entry_keeps_trying() : errorText(problem.error)}</p>
					<div class="actions">{@render copying()}</div>
				{:else}
					<p><strong>{m.entry_not_deleted()}</strong> {errorText(problem.error)}</p>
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
		fileOf={(id) => writing.fileOf(id)}
		onimages={(found) => (writing.inText = found)}
		onchange={(images, isUndone) => writing.changeText(images, isUndone)}
		onfiles={addFiles}
		onenlarge={(index) => (enlarged = index)}
		onescape={() => title.focus()}
		bind:this={editor!}
	/>
	<Attachments {writing} {editable} onenlarge={(id) => (enlarged = id)} />
	<PastVersions
		{writing}
		canChange={editable || problem?.kind === "out_of_date"}
		tags={withDeleted}
		onrestored={() => onopen(writing.id, m.version_restored())}
		oncleared={() => title.focus()}
	/>
</article>

{#snippet copying()}
	<Button onclick={copy}>{m.entry_copy()}</Button>
	<span role="status">{copied}</span>
{/snippet}

{#if enlarged !== undefined}
	<LargeImage
		inText={writing.inText}
		below={writing.below}
		fileOf={(id) => writing.fileOf(id)}
		start={enlarged}
		change={editable ? { describe: (index, description) => editor.describeImage(index, description), moveBelow, moveIntoText: (file) => editor.putImage(file) } : undefined}
		onclose={() => (enlarged = undefined)}
	/>
{/if}

{#if writing.question}
	{const { isAboutFiles } = $derived(writing.question)}
	<Dialog title={isAboutFiles ? m.leave_files_title() : m.leave_title()} onclose={() => writing.question?.answer(false)}>
		{#if !isAboutFiles || problem?.kind === "not_saved"}<p>{m.leave_text()}</p>{/if}
		{#if isAboutFiles || writing.notAdded.length}
			<p>{m.leave_files_text()}</p>
			<ul>
				{#each writing.notAdded as { file, failure } (file)}
					<li>{#if failure}{m.file_not_added({ name: shownName(file.name) })} {errorText(failure)}{:else}<bdi translate="no">{shownName(file.name)}</bdi>{/if}</li>
				{/each}
			</ul>
		{/if}
		{#snippet actions(close)}
			{#if !isAboutFiles || problem?.kind === "not_saved"}{@render copying()}{/if}
			<Button look="danger" onclick={() => writing.question?.answer(true)}>{isAboutFiles ? m.leave_files_confirm() : m.leave_confirm()}</Button>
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
		align-content: start;
		min-height: 75dvh;
	}

	.dropping {
		border-radius: var(--corner);
		outline: 2px dashed var(--accent);
		outline-offset: calc(var(--unit) * 4);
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
