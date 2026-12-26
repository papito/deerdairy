<script lang="ts">
	import Icon from "../controls/Icon.svelte";
	import { fullDay } from "../dates.ts";
	import { m } from "../paraglide/messages.js";

	type Props = { date: string; editable: boolean; onchange: (date: string) => void };

	const { date, editable, onchange }: Props = $props();

	const earliest = "1000-01-01"; // while a year such as 2026 is typed, the field also has the years 2, 20 and 202
	let before = $state<string>(); // the date before the change, while the field is open
	let button = $state<HTMLButtonElement>();
	let hasFocus = false;

	function close(keepsFocus: boolean) {
		if (before === undefined) return; // removing the field ends its focus too
		before = undefined;
		hasFocus = keepsFocus;
	}

	function press(event: KeyboardEvent) {
		if (event.key !== "Enter" && event.key !== "Escape") return;
		event.preventDefault();
		if (event.key === "Escape" && before !== date) onchange(before!);
		close(true);
	}

	$effect(() => {
		if (button && hasFocus) button.focus();
	});
</script>

{#if before !== undefined}
	<input
		type="date"
		aria-label={m.entry_date()}
		autocomplete="off"
		min={earliest}
		max="9999-12-31"
		value={date}
		oninput={({ currentTarget: { value, validity } }) => value && validity.valid && onchange(value)}
		onkeydown={press}
		onblur={() => close(false)}
		{@attach (input) => input.focus()}
	/>
{:else if editable}
	<button type="button" title={m.entry_change_date()} bind:this={button} onclick={() => (before = date)}>
		<span translate="no">{fullDay(date)}</span> <Icon name="down" />
	</button>
{:else}
	<span translate="no">{fullDay(date)}</span>
{/if}

<style>
	button,
	input {
		min-height: calc(var(--unit) * 10);
		padding: calc(var(--unit) * 0.5) calc(var(--unit) * 2);
		border: 1px solid transparent;
		border-radius: var(--corner);
		background: none;
		font: inherit;
		text-align: start;
	}

	button {
		display: inline-flex;
		align-items: center;
		gap: 0.4em;
		margin-inline-start: calc(var(--unit) * -2);
		cursor: pointer;
	}

	button :global(svg) {
		color: var(--ink-soft);
		font-size: var(--text-size);
	}

	button:hover {
		background: var(--hover);
	}

	input {
		max-width: 100%;
		border-color: var(--field);
		background: var(--paper);
	}
</style>
