<script lang="ts">
	import { onMount } from "svelte";
	import { dayName } from "../clock.svelte.ts";
	import Mark from "../controls/Mark.svelte";
	import { m } from "../paraglide/messages.js";
	import type { DaySummary, Tag } from "../server.svelte.ts";

	type Props = {
		day: DaySummary;
		cell: HTMLElement;
		tags: Tag[];
		/** The tip covers this only if there is no other space in the window. */
		beside: HTMLElement;
		onenter: () => void;
		onleave: () => void;
	};

	const { day, cell, tags, beside, onenter, onleave }: Props = $props();

	const space = 8; // pixels

	let tip: HTMLElement;

	onMount(() => tip.showPopover());

	$effect(() => {
		void tags;
		const [box, row, calendar] = [tip, cell, beside].map((element) => element.getBoundingClientRect()) as [DOMRect, DOMRect, DOMRect];
		const fitsBeside = calendar.right + space + box.width + space <= innerWidth;
		const below = [calendar.bottom, row.bottom].find((edge) => edge + space + box.height <= innerHeight);
		const under = below === undefined ? row.top - space - box.height : below + space;
		tip.style.left = `${fitsBeside ? calendar.right + space : calendar.left}px`;
		tip.style.top = `${Math.max(space, fitsBeside ? Math.min(row.top, innerHeight - box.height - space) : under)}px`;
	});
</script>

<!-- The cell has all of this in its label. -->
<div popover="manual" aria-hidden="true" bind:this={tip} onpointerenter={onenter} onpointerleave={onleave}>
	<strong translate="no">{dayName(day.date)}</strong>
	<span class="soft">{m.entries({ number: day.entries })}</span>
	<ul class="plain">
		{#each tags as tag (tag.id)}
			<li><Mark {...tag} /> <span translate="no">{tag.name}</span></li>
		{/each}
	</ul>
</div>

<style>
	div {
		inset: auto;
		width: max-content;
		max-width: min(250px, 100vw - 16px);
		margin: 0;
		padding: calc(var(--unit) * 2.5) calc(var(--unit) * 3.5);
		border: 1px solid transparent;
		border-radius: var(--corner);
		background: var(--paper);
		box-shadow: var(--shadow-raised);
		color: var(--ink);
		font-size: var(--small-size);
	}

	strong,
	.soft {
		display: block;
	}

	ul {
		display: grid;
		gap: 2px;
		margin-top: var(--unit);
	}

	li {
		display: grid;
		grid-template-columns: 1.5em minmax(0, 1fr);
		align-items: baseline;
		justify-items: start;
		overflow-wrap: anywhere;
	}
</style>
