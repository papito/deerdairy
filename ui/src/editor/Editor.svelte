<script lang="ts">
	import { onMount } from "svelte";
	import type { TextImage } from "../addresses.ts";
	import type { Attachment } from "../server.svelte.ts";
	import type { Place } from "../uploads.svelte.ts";
	import { createEditor, type Format, type TextEditor } from "./editor.ts";
	import LinkDialog from "./LinkDialog.svelte";
	import "./text.css";
	import Toolbar from "./Toolbar.svelte";

	type Props = {
		text: string;
		editable: boolean;
		/** Whether the browser may check the spelling. */
		spellcheck?: boolean;
		/** Starts with the cursor in the text. */
		autofocus?: boolean;
		/** A short text at the end of the toolbar. */
		status?: string;
		/** How many pixels at the top of the window are covered. */
		coveredHeight?: number;
		fileOf: (id: string) => Attachment;
		/** Called once, when the text is shown. */
		onimages: (images: TextImage[]) => void;
		onchange: (images: TextImage[], isUndone: boolean) => void;
		onfiles: (data: DataTransfer, place: Place) => void;
		onenlarge: (index: number) => void;
		onescape: () => void;
	};

	const { text, editable, spellcheck = false, autofocus, status, coveredHeight = 0, fileOf, onimages, onchange, onfiles, onenlarge, onescape }: Props = $props();

	let root: HTMLElement;
	let editor: TextEditor | undefined;
	let format = $state.raw<Format>();
	let isLinking = $state(false);

	/** The text as it has to be stored. It is the original one, byte for byte, until something is changed. */
	export const readText = () => editor?.readText() ?? text;

	/** The text with its formatting, for the clipboard. */
	export const readHTML = () => editor?.readHTML() ?? "";

	/** About as many as the text has. Unlike reading the text, this takes no time. */
	export const countCharacters = () => editor?.countCharacters() ?? 0;

	export const putImage = (file: Attachment) => editor!.putImage(file);
	export const takeImage = (index: number) => editor!.takeImage(index);
	export const describeImage = (index: number, description: string) => editor!.describeImage(index, description);

	onMount(() => {
		const creating = createEditor(root, {
			text,
			isEditable: () => editable,
			isSpellChecked: () => spellcheck,
			coveredHeight: () => coveredHeight,
			fileOf,
			onchange,
			onfiles,
			onenlarge,
			onformat: (now) => (format = now),
			onlink: () => (isLinking = true),
			onescape,
		}).then((created) => {
			editor = created;
			onimages(editor.images());
			if (autofocus) editor.focus();
			return created;
		});
		return () => void creating.then((created) => created.destroy());
	});

	$effect(() => {
		void [editable, spellcheck];
		editor?.update();
	});

	$effect(() => {
		if (coveredHeight) editor?.keepCursorVisible();
	});
</script>

<div class="editor">
	{#if editable}
		<Toolbar {format} {status} onaction={(action) => editor!.run(action)} onlink={() => (isLinking = true)} onescape={() => editor!.focus()} />
	{/if}
	<div bind:this={root}></div>
</div>
{#if isLinking}
	<LinkDialog
		address={format?.link?.href}
		onsave={(address) => editor!.setLink(address)}
		onremove={() => editor!.removeLink()}
		onclose={() => (isLinking = false)}
	/>
{/if}

<style>
	.editor {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: calc(var(--unit) * 4);
	}
</style>
