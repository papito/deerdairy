<script lang="ts">
	import { findImages } from "../addresses.ts";
	import Text from "../editor/Text.svelte";
	import { m } from "../paraglide/messages.js";
	import { type Attachment, server } from "../server.svelte.ts";
	import AttachedFiles from "./AttachedFiles.svelte";
	import LargeImage from "./LargeImage.svelte";

	const { text, attachments = [] }: { text: string; attachments?: Attachment[] } = $props();

	let inText = $derived(findImages(text)); // a guess, until the text is read
	const below = $derived(attachments.filter(({ id }) => !inText.some((image) => image.id === id)));
	let enlarged = $state<number | string>();

	const fileOf = (id: string): Attachment => attachments.find((file) => file.id === id) ?? { id, name: "", type: "", size: 0, damaged: true };
</script>

{#if text.trim()}<Text {text} images={{ fileOf, onfound: (found) => (inText = found), onenlarge: (index) => (enlarged = index) }} />{/if}
{#if below.length}<AttachedFiles files={below} onenlarge={(id) => (enlarged = id)} />{/if}
{#if server.files.hasCards(attachments)}<p class="soft">{m.file_save_note()}</p>{/if}
{#if enlarged !== undefined}<LargeImage {inText} {below} {fileOf} start={enlarged} onclose={() => (enlarged = undefined)} />{/if}

<style>
	p {
		font-size: var(--small-size);
	}
</style>
