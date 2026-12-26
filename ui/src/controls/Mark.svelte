<script lang="ts">
	/** The smallest sign for a tag: its emoji, a dot in its color, or a ring if it has neither. The name must be nearby. */
	const { color, emoji }: { color?: string; emoji?: string } = $props();
</script>

{#if emoji}
	<span class="emoji" translate="no" aria-hidden="true">{emoji}</span>
{:else}
	<span class={["dot", { ring: !color }]} data-color={color}></span>
{/if}

<style>
	span {
		flex: none;
	}

	.emoji {
		line-height: 1.2;
	}

	/* Forced colors replace backgrounds, but not borders. */
	.dot {
		width: 0.62em;
		height: 0.62em;
		border: 0.31em solid var(--tag);
		border-radius: 50%;
		background: var(--tag);
	}

	.ring {
		border-width: 1.5px;
		background: none;
	}
</style>
