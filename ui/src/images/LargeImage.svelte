<script lang="ts">
	import type { TextImage } from "../addresses.ts";
	import { shownName } from "../attachments.ts";
	import Button from "../controls/Button.svelte";
	import Dialog from "../controls/Dialog.svelte";
	import Field from "../controls/Field.svelte";
	import { errorText } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import { type Attachment, server } from "../server.svelte.ts";
	import Picture from "./Picture.svelte";
	import SaveButton from "./SaveButton.svelte";

	type Props = {
		inText: TextImage[];
		below: Attachment[];
		fileOf: (id: string) => Attachment;
		/** Which image to show first: the index of one in the text, or the identifier of one below it. */
		start: number | string;
		/** Without this, nothing can be changed. The indexes are those of images in the text. */
		change?: { describe: (index: number, description: string) => void; moveBelow: (index: number) => void; moveIntoText: (file: Attachment) => void };
		onclose: () => void;
	};

	const { inText, below, fileOf, start, change, onclose }: Props = $props();

	const images = $derived([
		...inText.map(({ id, description }) => ({ file: fileOf(id), description })),
		...below.filter(({ image }) => image).map((file) => ({ file, description: "" })),
	]);
	/** An attachment can be in the text several times. */
	const indexesOf = (id: string) => images.flatMap(({ file }, i) => (file.id === id ? [i] : []));
	function at(index: number) {
		const { id } = images[index]!.file;
		return { id, occurrence: indexesOf(id).indexOf(index) };
	}

	// svelte-ignore state_referenced_locally
	const first = at(typeof start === "number" ? start : images.findLastIndex(({ file }) => file.id === start));
	/** This is not an index, because other images can come and go meanwhile. */
	let shown = $state.raw(first);
	const index = $derived(indexesOf(shown.id)[shown.occurrence] ?? -1);
	const isInText = $derived(index < inText.length);
	const { file, description } = $derived(images[index]!);
	const name = $derived(shownName(file.name));
	const canSave = $derived(server.files.canShow(file) && !!file.type); // otherwise, the card has the button
	let failure = $state.raw<unknown>();
	const number = $derived(m.image_number({ number: index + 1, total: images.length }));
	let view = $state<HTMLElement>();

	$effect(() => view?.focus());

	$effect(() => {
		if (index < 0) onclose();
	});

	function go(step: number) {
		shown = at((index + step + images.length) % images.length);
		failure = undefined;
	}

	function move(close: () => void) {
		close();
		if (isInText) change!.moveBelow(index);
		else change!.moveIntoText(file);
	}

	function press(event: KeyboardEvent) {
		if (images.length === 1 || !["ArrowLeft", "ArrowRight"].includes(event.key) || event.target instanceof HTMLInputElement) return;
		event.preventDefault();
		go((event.key === "ArrowLeft") === (getComputedStyle(view!).direction === "ltr") ? -1 : 1);
	}
</script>

{#if index >= 0}
	<!-- svelte-ignore a11y_no_static_element_interactions -->
	<div class="keys" onkeydown={press}>
		<Dialog title={images.length > 1 ? number : m.image()} isImage {onclose}>
			{#snippet children()}
				<div class="view" role="group" tabindex="-1" aria-label={description || name || m.image()} translate="no" bind:this={view}>
					{#key file.id}<Picture {file} {description} kind="large" />{/key}
				</div>
				{#if change && isInText}
					<Field label={m.image_description()} bind:value={() => description, (now) => change.describe(index, now)} />
				{:else if change}
					<p class="soft">{m.image_describe_below()}</p>
				{:else if description}
					<p translate="no">{description}</p>
				{/if}
				{#if canSave || server.files.hasCards([file])}<p class="soft">{m.file_save_note()}</p>{/if}
				{#if failure}<p class="failure" role="alert">{errorText(failure)}</p>{/if}
				<p class="screen-reader-only" role="status">{#if shown !== first}{number} <span translate="no">{description || name}</span>{/if}</p>
			{/snippet}
			{#snippet actions(close)}
				{#if images.length > 1}
					<span class="steps">
						<Button icon="back" label={m.image_previous()} onclick={() => go(-1)} />
						<span class="soft" aria-hidden="true">{number}</span>
						<Button icon="next" label={m.image_next()} onclick={() => go(1)} />
					</span>
				{/if}
				{#if change}<Button onclick={() => move(close)}>{isInText ? m.image_move_below() : m.image_move_into_text()}</Button>{/if}
				{#if canSave}<SaveButton {file} bind:failure />{/if}
				<Button onclick={close}>{m.close()}</Button>
			{/snippet}
		</Dialog>
	</div>
{/if}

<style>
	.keys {
		display: contents;
	}

	.view {
		--widest: calc(100vw - var(--unit) * 20);
		--tallest: max(100dvh - var(--unit) * 75, 8em);
		align-self: center;
	}

	p {
		overflow-wrap: anywhere;
	}

	.failure {
		color: var(--danger);
	}

	.steps {
		display: flex;
		align-items: center;
		gap: calc(var(--unit) * 2);
		margin-inline-end: auto;
	}
</style>
