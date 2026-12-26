<script lang="ts">
	import type { ComponentProps } from "svelte";
	import type { HTMLButtonAttributes } from "svelte/elements";
	import Icon from "./Icon.svelte";

	type Props = HTMLButtonAttributes & {
		look?: "plain" | "primary" | "quiet" | "danger";
		// A button with only an icon needs a label.
		icon?: ComponentProps<typeof Icon>["name"];
		label?: string;
	};

	const { look = "plain", icon, label, children, ...rest }: Props = $props();
</script>

<button type="button" class={[look, { alone: !children }]} aria-label={label} title={label} {...rest}>
	{#if icon}<Icon name={icon} />{/if}
	{@render children?.()}
</button>

<style>
	button {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		gap: calc(var(--unit) * 1.5);
		min-width: calc(var(--unit) * 8);
		min-height: calc(var(--unit) * 8);
		padding: calc(var(--unit) * 0.75) calc(var(--unit) * 3);
		/* Forced colors make this border visible. */
		border: 1px solid transparent;
		border-radius: var(--corner);
		background: var(--button);
		box-shadow: var(--shadow);
		font-weight: 500;
		line-height: 1.2;
		text-wrap: balance;
		cursor: pointer;
	}

	button:hover {
		background: var(--button-hover);
	}

	.alone {
		padding-inline: 0;
	}

	.primary {
		background: var(--accent);
		box-shadow: none;
		color: var(--accent-ink);
	}

	.primary:hover {
		background: var(--accent-hover);
	}

	.quiet {
		background: transparent;
		box-shadow: none;
	}

	.quiet:hover {
		background: var(--hover);
	}

	[aria-pressed="true"] {
		background: var(--accent-soft);
	}

	.plain[aria-pressed="true"] {
		border-color: var(--accent);
	}

	.danger {
		color: var(--danger);
	}

	[aria-disabled="true"] {
		opacity: 0.6;
		cursor: default;
	}
</style>
