<script lang="ts">
	import type { Mark } from "../server.svelte.ts";

	/** A text with the parts that match a search. They are in order and do not overlap. */
	const { text, marks = [] }: { text: string; marks?: Mark[] } = $props();
</script>

{#each marks as { start, end }, i (i)}{text.slice(marks[i - 1]?.end ?? 0, start)}<mark>{text.slice(start, end)}</mark>{/each}{text.slice(marks.at(-1)?.end ?? 0)}

<style>
	mark {
		border-radius: 2px;
		background: var(--found);
		color: var(--ink);
		text-decoration: underline;
		text-underline-offset: 0.15em;
	}
</style>
