<script lang="ts">
	import { countFiles, shownName } from "../attachments.ts";
	import Icon from "../controls/Icon.svelte";
	import Marked from "../controls/Marked.svelte";
	import Picture from "../images/Picture.svelte";
	import { m } from "../paraglide/messages.js";
	import { type Attachment, type DeletedTag, type ListedEntry, server, type Tag } from "../server.svelte.ts";
	import EntryTags from "./EntryTags.svelte";

	type Props = Pick<ListedEntry, "firstLineMarks" | "excerpt" | "matchingNames" | "otherMatchingNames"> & {
		firstLine: string;
		attachments?: Attachment[];
		/** They are the only content if there is neither text nor attachments. */
		ids?: string[];
		tags: Map<string, Tag | DeletedTag>;
		onopen: () => void;
	};

	/** What a list shows of an entry. The card around it must have a position, so that all of it can be clicked. */
	const { firstLine, firstLineMarks, excerpt, matchingNames, otherMatchingNames, attachments, ids, tags, onopen }: Props = $props();

	const id = $props.id();
	const mostImages = 4;

	const files = $derived(countFiles(attachments));
	const images = $derived((attachments ?? []).filter(server.files.canShow));
	const shown = $derived(images.length > mostImages ? images.slice(0, mostImages - 1) : images);
</script>

<button type="button" aria-describedby={excerpt || matchingNames ? id : undefined} onclick={onopen}>
	{#if firstLine}<span class={["line", { whole: firstLineMarks }]} translate="no"><Marked text={firstLine} marks={firstLineMarks} /></span>{:else if files}<span class="line" translate="yes">{files}</span>{:else}<EntryTags {ids} {tags} />{/if}
</button>
{#if excerpt || matchingNames}
	<div {id} class="found" translate="no">
		{#if excerpt}<p dir="auto"><Marked {...excerpt} /></p>{/if}
		{#each matchingNames as { text, marks }, i (i)}
			<p class="name"><Icon name="clip" /><bdi><Marked text={shownName(text)} {marks} /></bdi></p>
		{/each}
		{#if otherMatchingNames}<p class="others" translate="yes">{m.search_other_names({ number: otherMatchingNames })}</p>{/if}
	</div>
{/if}
{#if images.length}
	<span class="images" role={firstLine ? "img" : undefined} aria-label={firstLine ? files : undefined} aria-hidden={firstLine ? undefined : true}>
		{#each shown as file (file.id)}<Picture {file} kind="tile" />{/each}
		{#if images.length > shown.length}<span class="more" translate="no">+{images.length - shown.length}</span>{/if}
	</span>
{/if}
{#if firstLine || files}<EntryTags {ids} {tags} />{/if}

<style>
	button {
		min-height: 24px;
		padding: 0;
		border: 0;
		background: none;
		text-align: start;
		cursor: pointer;
	}

	/* The whole card can be clicked. */
	button::after {
		position: absolute;
		inset: 0;
		border-radius: var(--corner);
		content: "";
	}

	button:focus-visible {
		outline: none;
	}

	button:focus-visible::after {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}

	/* With columns of minmax(0, 1fr), WebKit needs half a second for a hundred results. */
	.found {
		display: grid;
		gap: var(--unit);
		color: var(--ink-soft);
		overflow-wrap: anywhere;
	}

	.name {
		display: flex;
		align-items: center;
		gap: calc(var(--unit) * 1.5);
	}

	.name,
	.others {
		font-size: var(--small-size);
	}

	.images {
		display: grid;
		grid-template-columns: repeat(4, minmax(0, calc(var(--unit) * 24)));
		gap: calc(var(--unit) * 1.5);
	}

	.more {
		display: grid;
		place-items: center;
		border-radius: calc(var(--corner) / 2);
		background: var(--hover);
		color: var(--ink-soft);
		font-size: var(--small-size);
		font-weight: 600;
	}

	.line {
		display: -webkit-box;
		overflow: hidden;
		font: 600 calc(var(--writing-size) * 0.95) / 1.4 var(--writing-font);
		overflow-wrap: anywhere;
		-webkit-box-orient: vertical;
		line-clamp: 2;
		-webkit-line-clamp: 2;
	}

	/* A match can be further down. */
	.whole {
		display: block;
	}
</style>
