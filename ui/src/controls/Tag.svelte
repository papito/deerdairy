<script lang="ts">
	import { m } from "../paraglide/messages.js";
	import Icon from "./Icon.svelte";

	type Props = {
		name: string;
		color?: string;
		emoji?: string;
		/** Shows a button that takes the tag away. */
		onremove?: () => void;
	};

	const { name, color, emoji, onremove }: Props = $props();
</script>

<span class="tag" data-color={color}>
	{#if emoji}<span translate="no" aria-hidden="true">{emoji}</span>{/if}
	<span class="name" translate="no">{name}</span>
	{#if onremove}
		<button type="button" aria-label={m.tag_remove({ name })} title={m.tag_remove({ name })} onclick={onremove}><Icon name="close" /></button>
	{/if}
</span>

<style>
	.tag {
		display: inline-flex;
		align-items: center;
		gap: 0.4em;
		max-width: 100%;
		min-height: calc(var(--unit) * 6);
		padding: 0.16em 0.65em;
		border-radius: calc(var(--corner) * 2);
		background: light-dark(color-mix(in srgb, var(--tag) 16%, var(--paper)), color-mix(in srgb, var(--tag) 24%, var(--paper)));
		font-size: var(--small-size);
		font-weight: 500;
		line-height: 1.35;
	}

	.name {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	button {
		display: grid;
		flex: none;
		place-items: center;
		width: 24px;
		height: 24px;
		margin-block: -0.16em;
		margin-inline-end: -0.5em;
		padding: 0;
		border: 0;
		border-radius: 50%;
		background: none;
		cursor: pointer;
	}

	button:hover {
		background: var(--hover);
	}
</style>
