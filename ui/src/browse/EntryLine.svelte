<script lang="ts">
	import type { DeletedTag, Tag } from "../server.svelte.ts";
	import EntryTags from "./EntryTags.svelte";

	type Props = {
		firstLine: string;
		/** They are the only content if there is no first line. */
		ids?: string[];
		tags: Map<string, Tag | DeletedTag>;
		onopen: () => void;
	};

	/** What a list shows of an entry. The card around it must have a position, so that all of it can be clicked. */
	const { firstLine, ids, tags, onopen }: Props = $props();
</script>

<button type="button" onclick={onopen}>
	{#if firstLine}<span class="line" translate="no">{firstLine}</span>{:else}<EntryTags {ids} {tags} />{/if}
</button>
{#if firstLine}<EntryTags {ids} {tags} />{/if}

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

	.line {
		display: -webkit-box;
		overflow: hidden;
		font: 600 calc(var(--writing-size) * 0.95) / 1.4 var(--writing-font);
		overflow-wrap: anywhere;
		-webkit-box-orient: vertical;
		line-clamp: 2;
		-webkit-line-clamp: 2;
	}
</style>
