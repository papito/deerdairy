<script lang="ts">
	import type { Snippet } from "svelte";
	import Icon from "./Icon.svelte";

	const { kind = "info", children }: { kind?: "info" | "warning"; children: Snippet } = $props();
</script>

<div class={kind} role={kind === "warning" ? "alert" : "status"}>
	<span><Icon name={kind} /></span>
	<div>{@render children()}</div>
</div>

<style>
	.info,
	.warning {
		display: flex;
		gap: calc(var(--unit) * 2.5);
		padding: calc(var(--unit) * 3) calc(var(--unit) * 4);
		border: 1px solid transparent;
		border-radius: var(--corner);
		background: var(--accent-soft);
	}

	.warning {
		background: var(--danger-soft);
	}

	div > div {
		min-width: 0;
	}

	/* Not set on the icon, because forced colors do not replace the color of an SVG. */
	span {
		margin-top: 0.15em;
		color: var(--accent);
	}

	.warning span {
		color: var(--danger);
	}
</style>
