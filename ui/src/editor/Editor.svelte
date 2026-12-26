<script lang="ts">
	import { onMount } from "svelte";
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
		onchange: () => void;
		onescape: () => void;
	};

	const { text, editable, spellcheck = false, autofocus, status, coveredHeight = 0, onchange, onescape }: Props = $props();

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

	onMount(() => {
		const creating = createEditor(root, {
			text,
			isEditable: () => editable,
			isSpellChecked: () => spellcheck,
			coveredHeight: () => coveredHeight,
			onchange,
			onformat: (now) => (format = now),
			onlink: () => (isLinking = true),
			onescape,
		}).then((created) => {
			editor = created;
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

	/** A file that is dropped beside the text would replace the page. */
	function ignoreFile(event: DragEvent) {
		if (event.defaultPrevented || !event.dataTransfer?.types.includes("Files")) return;
		event.preventDefault();
		event.dataTransfer.dropEffect = "none";
	}
</script>

<svelte:window ondragover={ignoreFile} ondrop={ignoreFile} />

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
