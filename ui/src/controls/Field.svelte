<script lang="ts">
	import type { HTMLInputAttributes } from "svelte/elements";
	import { m } from "../paraglide/messages.js";
	import Button from "./Button.svelte";
	import Icon from "./Icon.svelte";

	type Props = HTMLInputAttributes & {
		label: string;
		hint?: string;
		error?: string;
		/** Whether the passphrase is visible. */
		shown?: boolean;
		/** Another field has the button that shows this passphrase. */
		noButton?: boolean;
	};

	let { label, hint, error, type, shown = $bindable(false), noButton, value = $bindable(""), ...rest }: Props = $props();

	const id = $props.id();
	let input: HTMLInputElement | undefined;

	// A screen reader must read a new error once: as part of the field if the focus moves there, and otherwise as an alert.
	const movesFocus = $derived(!!error && document.activeElement !== input);

	$effect(() => {
		if (error) input!.focus();
	});
</script>

<div class="field">
	<label for={id}>{label}</label>
	<input
		{id}
		type={type === "password" && shown ? "text" : type}
		autocomplete="off"
		autocapitalize="off"
		autocorrect="off"
		spellcheck="false"
		aria-invalid={error ? true : undefined}
		aria-describedby={hint ? `${id}-hint ${id}-error` : `${id}-error`}
		bind:this={input}
		bind:value
		{...rest}
	/>
	{#if type === "password" && !noButton}
		<span class="show">
			<Button look="quiet" aria-label={`${shown ? m.passphrase_hide() : m.passphrase_show()} ${label}`} onclick={() => (shown = !shown)}>
				{shown ? m.passphrase_hide() : m.passphrase_show()}
			</Button>
		</span>
	{/if}
	{#if hint}<p id={`${id}-hint`} class="hint">{hint}</p>{/if}
	<div id={`${id}-error`} class="error" role={movesFocus ? undefined : "alert"}>
		{#if error}<Icon name="warning" /> <span>{error}</span>{/if}
	</div>
</div>

<style>
	.field {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		align-items: center;
		gap: var(--unit);
	}

	label {
		grid-area: 1 / 1;
		font-weight: 600;
	}

	/* The button comes after the input, so that Tab reaches the input first. */
	.show {
		grid-area: 1 / 2;
	}

	input,
	.hint,
	.error {
		grid-column: 1 / -1;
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
