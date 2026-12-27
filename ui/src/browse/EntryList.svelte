<script lang="ts" generics="Item extends { id: string }">
	import { onMount, type Snippet, untrack } from "svelte";
	import Button from "../controls/Button.svelte";
	import Message from "../controls/Message.svelte";
	import type { Listing } from "../listing.svelte.ts";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";

	type Props = {
		listing: Listing<Item, any, any>;
		/** The entry that the writer comes back from. */
		opened?: string;
		/** Shows a part of the list. Every entry needs an element with data-entry. before is the day of the last entry before the part. */
		children: Snippet<[items: Item[], before: string | undefined]>;
	};

	const { listing, opened, children }: Props = $props();

	let root: HTMLElement;

	$effect(() => {
		if (server.covered) return;
		void server.changes;
		untrack(() => listing.refresh());
	});

	const elementOf = (id: string | undefined) => root.querySelector<HTMLElement>(`[data-entry="${id}"]`);

	onMount(() => {
		const { position } = listing;
		if (position) {
			const entry = elementOf(position.id);
			scrollTo(0, position.scroll);
			if (entry) scrollBy(0, entry.getBoundingClientRect().top - position.top);
		}
		if (document.activeElement === document.body) elementOf(opened)?.querySelector("button")?.focus({ preventScroll: true });
	});

	export const firstButton = () => root.querySelector<HTMLElement>("[data-entry] button");

	/** Called before the list is gone, because its place in the window can be found only until then. */
	export function remember() {
		const first = [...root.querySelectorAll<HTMLElement>("[data-entry]")].find((entry) => entry.getBoundingClientRect().bottom > 0);
		listing.position = { scroll: scrollY, id: first?.dataset.entry, top: first?.getBoundingClientRect().top ?? 0 };
	}

	const observer = new IntersectionObserver((changes) => {
		for (const { target, isIntersecting } of changes) if (isIntersecting) listing.look(parts.indexOf(target), heightOf);
	});
	const parts: Element[] = [];

	function watch(element: Element, i: number) {
		parts[i] = element;
		observer.observe(element);
		return () => observer.unobserve(element);
	}

	/** The part with the focus stays, because the keyboard would otherwise start at the top again. */
	function heightOf(i: number) {
		const part = parts[i]!;
		return part.contains(document.activeElement) ? undefined : part.getBoundingClientRect().height;
	}
</script>

<div class="list" bind:this={root}>
	{#each listing.parts as { items, height, after }, i (i)}
		<div class="part" style:height={items ? undefined : `${height ?? 0}px`} {@attach (element) => watch(element, i)}>
			{#if items}{@render children(items, after?.date)}{/if}
		</div>
	{/each}
</div>
{#if listing.failure}
	<Message kind="warning">
		<p>{listing.failure}</p>
		<Button onclick={() => listing.refresh()}>{m.try_again()}</Button>
	</Message>
{/if}

<style>
	.list,
	.part {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		align-content: start;
		gap: var(--entry-gap);
	}

	p {
		margin-bottom: calc(var(--unit) * 2);
	}
</style>
