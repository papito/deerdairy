<script lang="ts">
	type Props = { label: string; checked: boolean; onchange: (checked: boolean) => void; disabled?: boolean };

	const { label, checked, onchange, disabled }: Props = $props();
</script>

<label>
	{label}
	<input type="checkbox" {disabled} bind:checked={() => checked, onchange} />
</label>

<style>
	label {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: calc(var(--unit) * 4);
	}

	input {
		flex: none;
		width: 24px;
		height: 24px;
		margin: 0;
		accent-color: var(--accent);
	}
</style>
