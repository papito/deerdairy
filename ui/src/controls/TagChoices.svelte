<script module lang="ts">
	/** The attributes of the field that offers the choices. */
	export const comboboxOf = (id: string, isOpen: boolean, active: number) =>
		({
			role: "combobox",
			"aria-expanded": isOpen,
			"aria-controls": id,
			"aria-autocomplete": "list",
			"aria-activedescendant": isOpen && active >= 0 ? `${id}-${active}` : undefined,
			autocomplete: "off",
			autocapitalize: "off",
			autocorrect: "off",
			spellcheck: "false",
			writingsuggestions: "false",
		}) as const;
</script>

<script lang="ts">
	import type { Snippet } from "svelte";
	import { m } from "../paraglide/messages.js";
	import type { Tag as TagData } from "../server.svelte.ts";
	import Tag from "./Tag.svelte";

	type Props = {
		/** The choices have the same one with their number, such as "id-0". */
		id: string;
		tags: TagData[];
		/** The number of the choice that the keyboard has reached. */
		active: number;
		isOpen: boolean;
		onchoose: (number: number) => void;
		/** More choices after the tags. */
		children?: Snippet;
	};

	/** The tags that a field offers while the writer types. The element around both must have a position. */
	const { id, tags, active, isOpen, onchoose, children }: Props = $props();
</script>

<!-- The focus stays in the field when a choice is clicked. -->
<div class="choices" {id} role="listbox" tabindex="-1" aria-label={m.tags()} hidden={!isOpen} onmousedown={(event) => event.preventDefault()}>
	{#each tags as tag, i (tag.id)}
		<div id={`${id}-${i}`} role="option" tabindex="-1" aria-selected={i === active} onclick={() => onchoose(i)} onkeydown={undefined}><Tag {...tag} /></div>
	{/each}
	{@render children?.()}
</div>

<style>
	.choices {
		position: absolute;
		top: 100%;
		inset-inline-start: 0;
		z-index: 2;
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		width: min(20em, 100%);
		margin-top: var(--unit);
		padding: calc(var(--unit) * 1.5);
		border: 1px solid transparent;
		border-radius: var(--corner);
		background: var(--paper);
		box-shadow: var(--shadow-raised);
	}

	.choices[hidden] {
		display: none;
	}

	.choices > :global([role="option"]) {
		min-height: 30px;
		padding: calc(var(--unit) * 1) calc(var(--unit) * 1.5);
		border-radius: calc(var(--corner) / 2);
		overflow: hidden;
		overflow-wrap: anywhere;
		cursor: pointer;
	}

	.choices > :global([role="option"]:hover),
	.choices > :global([aria-selected="true"]) {
		background: var(--accent-soft);
	}
</style>
