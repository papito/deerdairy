<script lang="ts">
	import Tag from "../controls/Tag.svelte";
	import type { DeletedTag, Tag as TagData } from "../server.svelte.ts";

	const { ids = [], tags }: { ids?: string[]; tags: Map<string, TagData | DeletedTag> } = $props();

	const shown = $derived(ids.flatMap((id) => tags.get(id) ?? []));
</script>

{#if shown.length > 0}
	<span class="tags">
		{#each shown as tag (tag.id)}<Tag {...tag} />{/each}
	</span>
{/if}

<style>
	.tags {
		display: flex;
		flex-wrap: wrap;
		gap: calc(var(--unit) * 1.5);
		min-width: 0;
	}
</style>
