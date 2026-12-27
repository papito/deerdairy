<script lang="ts">
	import type { Snippet } from "svelte";
	import { fileSize, kindOf, shownName } from "../attachments.ts";
	import Icon from "../controls/Icon.svelte";
	import { errorText } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import type { Attachment } from "../server.svelte.ts";
	import SaveButton from "./SaveButton.svelte";

	/** The card can be in a paragraph, where HTML allows only inline elements. */
	const { file, children }: { file: Attachment; children?: Snippet } = $props();

	const isKnown = $derived(!!file.type);
	let failure = $state.raw<unknown>();
</script>

<span class="card">
	<Icon name="clip" />
	<span class="about">
		{#if file.name}<bdi translate="no">{shownName(file.name)}</bdi>{/if}
		{#if file.damaged}
			<span class="soft">{m.file_damaged()}</span>
		{:else}
			{#if isKnown}<span class="soft">{kindOf(file)}<span translate="no">{" · "}{fileSize(file.size)}</span></span>{/if}
			{#if file.image}<span class="soft">{m.image_unusable()}</span>{/if}
		{/if}
		{#if failure}<span class="failure" role="alert">{errorText(failure)}</span>{/if}
	</span>
	{#if isKnown && !file.damaged}<SaveButton {file} bind:failure />{/if}
	{@render children?.()}
</span>

<style>
	.card {
		display: flex;
		align-items: center;
		gap: calc(var(--unit) * 3);
		min-height: calc(var(--unit) * 14);
		padding: calc(var(--unit) * 1.5) calc(var(--unit) * 3);
		border: 1px solid transparent;
		border-radius: var(--corner);
		background: var(--paper);
		box-shadow: var(--shadow);
		font: var(--text-size) / 1.45 var(--font);
		white-space: normal;
	}

	.about {
		display: flex;
		flex: 1;
		flex-wrap: wrap;
		gap: 0 calc(var(--unit) * 3);
		align-items: baseline;
		min-width: 0;
	}

	bdi {
		overflow-wrap: anywhere;
	}

	.soft {
		font-size: var(--small-size);
	}

	.failure {
		flex-basis: 100%;
		color: var(--danger);
	}

	.card > :global(button) {
		flex: none;
	}
</style>
