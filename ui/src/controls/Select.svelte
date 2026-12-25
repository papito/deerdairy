<script lang="ts" generics="Value">
	import Icon from "./Icon.svelte";

	type Props = { label: string; choices: { value: Value; text: string }[]; value: Value; onchange: () => void; disabled?: boolean };

	let { label, choices, value = $bindable(), onchange, disabled }: Props = $props();

	const id = $props.id();
</script>

<div>
	<label for={id}>{label}</label>
	<span>
		<select {id} {disabled} {onchange} bind:value>
			{#each choices as { value, text } (value)}<option {value}>{text}</option>{/each}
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
