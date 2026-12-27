<script lang="ts">
	import Button from "../controls/Button.svelte";
	import { shownName } from "../attachments.ts";
	import { m } from "../paraglide/messages.js";
	import { type Attachment, server } from "../server.svelte.ts";
	import FileCard from "./FileCard.svelte";
	import Picture from "./Picture.svelte";

	type Props = {
		files: Attachment[];
		onenlarge: (id: string) => void;
		onremove?: (id: string) => void;
	};

	const { files, onenlarge, onremove }: Props = $props();

	const { canShow } = server.files;
	const images = $derived(files.filter(canShow));
	const others = $derived(files.filter((file) => !canShow(file)));
</script>

{#snippet remove({ id, name }: Attachment)}
	{#if onremove}<Button icon="close" label={m.file_remove({ name: shownName(name) || m.file_damaged() })} onclick={() => onremove(id)} />{/if}
{/snippet}

{#if images.length}
	<ul class="plain images">
		{#each images as file (file.id)}
			<li data-file={file.id}><Picture {file} kind="tile" onenlarge={() => onenlarge(file.id)} />{@render remove(file)}</li>
		{/each}
	</ul>
{/if}
{#if others.length}
	<ul class="plain">
		{#each others as file (file.id)}
			<li><FileCard {file}>{@render remove(file)}</FileCard></li>
		{/each}
	</ul>
{/if}

<style>
	ul {
		display: grid;
		gap: calc(var(--unit) * 2);
	}

	.images {
		grid-template-columns: repeat(auto-fill, minmax(calc(var(--unit) * 42), 1fr));
	}

	.images li {
		position: relative;
	}

	.images li > :global(button + button) {
		position: absolute;
		inset-block-start: calc(var(--unit) * 1.5);
		inset-inline-end: calc(var(--unit) * 1.5);
	}
</style>
