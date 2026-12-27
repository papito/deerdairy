<script lang="ts">
	import Button from "../controls/Button.svelte";
	import Icon from "../controls/Icon.svelte";
	import TagChoices, { comboboxOf } from "../controls/TagChoices.svelte";
	import { isComposing } from "../keys.ts";
	import { m } from "../paraglide/messages.js";
	import type { Tag } from "../server.svelte.ts";
	import type { Trail } from "../trail.svelte.ts";
	import { everything, hasWords } from "./places.ts";

	type Props = {
		trail: Trail;
		tags: Map<string, Tag>;
		/** The writer wants to go on with the results. */
		onenter: () => void;
		onleave: () => void;
	};

	const { trail, tags, onenter, onleave }: Props = $props();

	const mostChoices = 5;
	const id = $props.id();
	const simplify = (text: string) => text.trim().normalize("NFKD").replace(/\p{M}/gu, "").toLowerCase();

	let input: HTMLInputElement;
	let typed = $state("");
	let isOpen = $state(false);
	let active = $state(-1);

	const list = $derived(trail.list.screen === "list" ? trail.list : everything);

	$effect.pre(() => {
		void trail.current;
		typed = list.text;
	});

	const names = $derived([...tags.values()].filter((tag) => !list.tags.includes(tag.id)).map((tag) => ({ tag, name: simplify(tag.name) })));
	/** The tags that have the end of the text in their name, with where that end starts. A longer end comes first. */
	const found = $derived.by(() => {
		const ends = [...typed.matchAll(/\S+/g)].map(({ index }) => ({ start: index, end: simplify(typed.slice(index)) }));
		return names.flatMap(({ tag, name }) => {
			const start = ends.find(({ end }) => end && name.includes(end))?.start;
			return start === undefined ? [] : [{ tag, start }];
		}).sort((a, b) => a.start - b.start).slice(0, mostChoices);
	});
	const isOffering = $derived(isOpen && found.length > 0);

	export function focus() {
		input.focus();
		input.select();
	}

	function search(text: string, chosen = list.tags) {
		typed = text;
		if (trail.current.place.screen === "list") {
			trail.change({ ...list, tags: chosen, text });
			scrollTo(0, 0);
		} else if (hasWords(text) || chosen !== list.tags) {
			trail.go({ ...list, tags: chosen, text });
		}
	}

	function choose(number: number) {
		const { tag, start } = found[number]!;
		close();
		search(typed.slice(0, start), [...list.tags, tag.id]);
	}

	function close() {
		isOpen = false;
		active = -1;
	}

	function type({ isComposing, data }: InputEvent) {
		isOpen = true;
		active = -1;
		// Unlike other input methods, Korean ones show the real characters from the start.
		if (!isComposing || /^\p{Script=Hangul}+$/u.test(data ?? "")) search(typed);
	}

	function press(event: KeyboardEvent) {
		if (isComposing(event)) return;
		const { key } = event;
		if ((key === "ArrowDown" || key === "ArrowUp") && found.length > 0) {
			active = key === "ArrowDown" ? (active + 1) % found.length : (active > 0 ? active : found.length) - 1;
			isOpen = true;
		} else if (key === "Enter" && isOffering && active >= 0) {
			choose(active);
		} else if (key === "Enter") {
			close();
			search(typed);
			onenter();
		} else if (key === "Escape") {
			if (isOffering) close();
			else if (typed) search("");
			else onleave();
		} else return;
		event.preventDefault();
	}
</script>

<search>
	<span class="icon"><Icon name="search" /></span>
	<input
		{...comboboxOf(`${id}-choices`, isOffering, active)}
		aria-label={m.search()}
		placeholder={m.search()}
		maxlength="500"
		bind:this={input}
		bind:value={typed}
		oninput={(event) => type(event as unknown as InputEvent)}
		onkeydown={press}
		onblur={close}
		oncompositionend={() => search(typed)}
	/>
	{#if typed}
		<span class="clear">
			<Button look="quiet" icon="close" label={m.search_clear()} onclick={() => {
				search("");
				input.focus();
			}} />
		</span>
	{/if}
	<TagChoices id={`${id}-choices`} tags={found.map(({ tag }) => tag)} {active} isOpen={isOffering} onchoose={choose} />
</search>

<style>
	search {
		position: relative;
		display: grid;
		align-items: center;
		min-width: 0;
	}

	search > * {
		grid-area: 1 / 1;
	}

	.icon {
		z-index: 1;
		display: grid;
		justify-self: start;
		margin-inline-start: calc(var(--unit) * 3);
		color: var(--ink-soft);
		pointer-events: none;
	}

	input {
		width: 100%;
		min-height: calc(var(--unit) * 10);
		padding-block: 0;
		padding-inline: calc(var(--unit) * 5 + 1.15em) calc(var(--unit) * 10);
		border: 1px solid var(--field);
		border-radius: var(--corner);
		background: var(--paper);
		text-overflow: ellipsis;
	}

	input::placeholder {
		color: var(--ink-soft);
		opacity: 1;
	}

	.clear {
		display: grid;
		justify-self: end;
		margin-inline-end: var(--unit);
	}
</style>
