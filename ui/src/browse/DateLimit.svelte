<script lang="ts">
	type Props = {
		label: string;
		/** Nothing means no limit. */
		day?: string;
		onchange: (day?: string) => void;
	};

	const { label, day = "", onchange }: Props = $props();
</script>

<!-- While a year is typed, the field goes through years such as 2, 20 and 202, which min refuses. -->
<label>
	{label}
	<input
		type="date"
		autocomplete="off"
		min="1000-01-01"
		max="9999-12-31"
		value={day}
		oninput={({ currentTarget: { value, validity } }) => validity.valid && onchange(value || undefined)}
	/>
</label>

<style>
	label {
		display: grid;
		gap: var(--unit);
		color: var(--ink-soft);
		font-size: var(--small-size);
		font-weight: 600;
	}

	input {
		min-height: calc(var(--unit) * 8);
		padding: 0 calc(var(--unit) * 3);
		border: 1px solid var(--field);
		border-radius: var(--corner);
		background: var(--paper);
		color: var(--ink);
		font-size: var(--text-size);
		font-weight: 400;
	}
</style>
