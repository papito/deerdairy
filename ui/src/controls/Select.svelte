<script lang="ts" generics="Value">
	import Icon from "./Icon.svelte";

	type Choice = {
		value: Value;
		text: string;
		/** The text is a date or a name, not one from the message file. */
		isContent?: boolean;
	};

	type Props = { label: string; choices: Choice[]; value: Value; onchange: (value: Value) => void; disabled?: boolean };

	const { label, choices, value, onchange, disabled }: Props = $props();

	const id = $props.id();
</script>

<div>
	<label for={id}>{label}</label>
	<span>
		<select {id} {disabled} bind:value={() => value, onchange}>
			{#each choices as { value, text, isContent } (value)}<option {value} translate={isContent ? "no" : undefined}>{text}</option>{/each}
		</select>
		<Icon name="down" />
	</span>
</div>

<style>
	div {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--unit) calc(var(--unit) * 4);
	}

	/* The arrow overlaps the end of the select. */
	span {
		display: grid;
		max-width: 100%;
		grid-template-columns: 1fr calc(var(--unit) * 9);
		align-items: center;
		justify-items: center;
	}

	span :global(svg) {
		grid-area: 1 / 2;
		pointer-events: none;
	}

	/* Without this, Safari ignores the height. */
	select {
		grid-area: 1 / 1 / 2 / 3;
		appearance: none;
		width: 100%;
		min-height: calc(var(--unit) * 8);
		padding-block: 0;
		padding-inline: calc(var(--unit) * 3) calc(var(--unit) * 9);
		border: 1px solid var(--field);
		border-radius: var(--corner);
		background: var(--paper);
		color: var(--ink);
	}

	select:disabled {
		color: var(--ink-soft);
		opacity: 1;
	}
</style>
