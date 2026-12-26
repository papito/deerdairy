<script lang="ts">
	import Tag from "../controls/Tag.svelte";
	import { errorText } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import type { Tag as TagData } from "../server.svelte.ts";
	import { byName } from "../tags.ts";
	import type { Writing } from "../writing.svelte.ts";

	type Props = {
		writing: Writing;
		tags: TagData[];
		editable: boolean;
		/** What the writer was typing here before the entry was loaded again. */
		started?: string;
	};

	const { writing, tags, editable, started = "" }: Props = $props();

	const mostChoices = 8;
	const id = $props.id();
	const simplify = (name: string) => name.trim().normalize().toLowerCase();

	let input = $state<HTMLInputElement>();
	// svelte-ignore state_referenced_locally
	let typed = $state(started);
	let isOpen = $state(false);
	let active = $state(-1);
	let isComposing = false; // with an input method
	let isDismissed = false; // with Escape, until the writer types or uses the arrow keys

	const shown = $derived(writing.tags.flatMap((tagId) => tags.find((tag) => tag.id === tagId) ?? []));
	const found = $derived(
		tags.filter((tag) => !writing.tags.includes(tag.id) && simplify(tag.name).includes(simplify(typed)))
			.sort(byName)
			.slice(0, mostChoices),
	);
	const same = $derived(tags.find((tag) => simplify(tag.name) === simplify(typed)));
	const canCreate = $derived(!!typed.trim() && !same);
	const count = $derived(found.length + (canCreate ? 1 : 0));
	const failure = $derived(writing.tagFailure);

	$effect(() => {
		if (failure && !typed) typed = failure.name;
	});

	$effect(() => {
		writing.confirmTag = confirm;
		return () => (writing.confirmTag = undefined);
	});

	$effect(() => {
		if (started) input?.focus();
	});

	/** What the writer is typing at the moment. */
	export const current = () => (isLeft() || isDismissed ? "" : typed);

	/** Adds the highlighted choice or what is typed, unless it is unfinished or was just refused. */
	function confirm() {
		if (!editable || isComposing || isDismissed || !typed.trim() || typed.trim() === failure?.name) return;
		add(active < 0 ? same : found[active]);
	}

	/** If the whole window loses the focus, the field gets it back later. */
	const isLeft = () => document.activeElement !== input;

	function add(tag?: TagData) {
		if (tag) writing.addTag(tag.id);
		else writing.createTag(typed.trim());
		typed = "";
		close();
	}

	function close() {
		isOpen = false;
		active = -1;
	}

	/** The button that has the focus goes away with its tag. */
	function remove(action: () => void) {
		action();
		input?.focus();
	}

	function press(event: KeyboardEvent) {
		if (event.isComposing) return;
		if (event.key === "ArrowDown" || event.key === "ArrowUp") {
			const step = event.key === "ArrowDown" ? 1 : -1;
			active = isOpen && active >= 0 ? (active + step + count) % count : step === 1 ? 0 : count - 1;
			isOpen = true;
			isDismissed = false;
		} else if (event.key === "Enter") {
			if (active >= 0 && active < found.length) add(found[active]);
			else if (typed.trim()) add(same);
		} else if (event.key === "Escape" && (isOpen || typed)) {
			if (!isOpen) typed = "";
			isDismissed = true;
			close();
		} else return;
		event.preventDefault();
	}
</script>

<div class="tags" role="group" aria-label={m.tags()}>
	{#each shown as tag (tag.id)}
		<Tag {...tag} onremove={editable ? () => remove(() => writing.removeTag(tag.id)) : undefined} />
	{/each}
	{#each writing.newTags as name (name)}
		<Tag {name} onremove={() => remove(() => writing.removeNewTag(name))} />
	{/each}
	{#if editable}
		<div class="adding">
			<input
				role="combobox"
				aria-label={m.tag_add()}
				aria-expanded={isOpen && count > 0}
				aria-controls={`${id}-choices`}
				aria-autocomplete="list"
				aria-activedescendant={isOpen && active >= 0 ? `${id}-${active}` : undefined}
				aria-invalid={failure ? true : undefined}
				aria-describedby={`${id}-error`}
				placeholder={m.tag_add()}
				autocomplete="off"
				autocapitalize="off"
				autocorrect="off"
				spellcheck="false"
				{...{ writingsuggestions: "false" }}
				bind:this={input}
				bind:value={typed}
				oninput={() => {
					isOpen = !!typed;
					active = -1;
					isDismissed = false;
					writing.tagFailure = undefined;
				}}
				onkeydown={press}
				onblur={() => {
					if (isLeft()) confirm();
					close();
				}}
				oncompositionstart={() => (isComposing = true)}
				oncompositionend={() => {
					isComposing = false;
					if (isLeft()) confirm();
				}}
			/>
			<!-- The focus stays in the field when a choice is clicked. -->
			<div class="choices" id={`${id}-choices`} role="listbox" tabindex="-1" aria-label={m.tags()} hidden={!isOpen || count === 0} onmousedown={(event) => event.preventDefault()}>
				{#each found as tag, i (tag.id)}
					<div id={`${id}-${i}`} role="option" tabindex="-1" aria-selected={i === active} onclick={() => add(tag)} onkeydown={undefined}><Tag {...tag} /></div>
				{/each}
				{#if canCreate}
					<div id={`${id}-${found.length}`} role="option" tabindex="-1" aria-selected={active === found.length} onclick={() => add()} onkeydown={undefined}>
						{m.tag_create({ name: typed.trim() })}
					</div>
				{/if}
			</div>
		</div>
	{/if}
	<div id={`${id}-error`} class="error" role="alert">{failure ? errorText(failure.error) : ""}</div>
</div>

<style>
	.tags {
		position: relative;
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: calc(var(--unit) * 1.5);
	}

	.adding {
		flex: 0 1 10em;
		min-width: 6em;
	}

	input {
		width: 100%;
		min-height: calc(var(--unit) * 8);
		padding: 0 calc(var(--unit) * 2);
		border: 1px solid transparent;
		border-radius: var(--corner);
		background: transparent;
		font-size: var(--small-size);
	}

	input::placeholder {
		color: var(--ink-faint);
		opacity: 1;
	}

	input:hover,
	input:focus {
		border-color: var(--field);
	}

	.choices {
		/* Below all tags, because the field can be too close to the edge of the window. */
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

	[role="option"] {
		min-height: 30px;
		padding: calc(var(--unit) * 1) calc(var(--unit) * 1.5);
		border-radius: calc(var(--corner) / 2);
		overflow: hidden;
		overflow-wrap: anywhere;
		cursor: pointer;
	}

	[role="option"]:hover,
	[aria-selected="true"] {
		background: var(--accent-soft);
	}

	.error {
		flex-basis: 100%;
		color: var(--danger);
	}

	.error:empty {
		display: none;
	}
</style>
