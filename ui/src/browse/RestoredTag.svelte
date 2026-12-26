<script lang="ts">
	import { m } from "../paraglide/messages.js";
	import type { TagToRestore } from "../server.svelte.ts";

	type Props = TagToRestore & {
		/** When the entry that is being restored was deleted. Without it, a past version or the tag itself is restored. */
		entryDeleted?: string;
	};

	/** What else happens when a tag is restored. */
	const { tag, replacement, entryDeleted }: Props = $props();

	/** The server counts an entry that went with its tag, and so was deleted at the same moment, among those that come back. */
	const counted = $derived(tag.deleted === entryDeleted ? 1 : 0);
	const [entries, returning] = $derived([tag.entries - counted, tag.returning - counted]);
</script>

{#if replacement}<p>{m.restore_tag_replaced({ name: replacement.name })}</p>{/if}
{#if entries}<p>{entryDeleted ? m.restore_tag_other_entries({ number: entries }) : m.restore_tag_entries({ number: entries })}</p>{/if}
{#if returning}<p>{m.restore_tag_returning({ number: returning })}</p>{/if}
