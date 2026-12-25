<script lang="ts">
	import type { HTMLInputAttributes } from "svelte/elements";
	import Icon from "./Icon.svelte";

	type Props = HTMLInputAttributes & { label: string; hint?: string; error?: string };

	let { label, hint, error, value = $bindable(""), ...rest }: Props = $props();

	const id = $props.id();
</script>

<div class="field">
	<label for={id}>{label}</label>
	<input
		{id}
		autocomplete="off"
		aria-invalid={error ? true : undefined}
		aria-describedby={hint ? `${id}-hint ${id}-error` : `${id}-error`}
		bind:value
		{...rest}
	/>
	{#if hint}<p id={`${id}-hint`} class="hint">{hint}</p>{/if}
	<div id={`${id}-error`} class="error" role="alert">
		{#if error}<Icon name="warning" /> <span>{error}</span>{/if}
	</div>
</div>

<style>
	.field {
		display: flex;
		flex-direction: column;
		gap: var(--unit);
	}

	label {
		font-weight: 600;
	}

	input {
		width: 100%;
		min-height: calc(var(--unit) * 8);
		padding: 0 calc(var(--unit) * 3);
		border: 1px solid var(--field);
		border-radius: var(--corner);
		background: var(--paper);
		color: var(--ink);
	}

	input:focus-visible {
		outline-offset: 1px;
	}

	input[aria-invalid="true"] {
		border-color: var(--danger);
	}

	.hint {
		color: var(--ink-soft);
		font-size: var(--small-size);
	}

	.error {
		display: flex;
		gap: calc(var(--unit) * 1.5);
		color: var(--danger);
	}

	.error:empty {
		display: none;
	}
</style>
