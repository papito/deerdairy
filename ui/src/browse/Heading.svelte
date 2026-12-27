<script lang="ts">
	import type { Snippet } from "svelte";

	type Props = {
		title: string;
		/** The title is a date or a name, not a text from the message file. */
		isContent?: boolean;
		/** What there is, for example "Today" and "3 entries". Nothing while it is still loading. */
		about: string[];
		/** What a screen reader says instead, for example only after the writer has stopped typing. */
		announcement?: string;
		children: Snippet;
	};

	const { title, isContent, about, announcement, children }: Props = $props();
</script>

<header>
	<div>
		<h1 tabindex="-1" translate={isContent ? "no" : undefined}>{title}</h1>
		<p class="soft" role={announcement === undefined ? "status" : undefined} aria-hidden={announcement !== undefined}>
			{#each about as part, i (part)}{#if i}<span translate="no">{" · "}</span>{/if}{part}{/each}
		</p>
		{#if announcement !== undefined}<p class="screen-reader-only" role="status">{announcement}</p>{/if}
	</div>
	<div class="actions">{@render children()}</div>
</header>

<style>
	header {
		display: flex;
		flex-wrap: wrap;
		align-items: end;
		justify-content: space-between;
		gap: calc(var(--unit) * 3) calc(var(--unit) * 4);
	}

	header > div:first-child {
		flex: 1 1 12em;
		min-width: 0;
	}

	h1 {
		outline: none;
		font-size: var(--title-size);
		font-weight: 650;
		line-height: 1.2;
	}

	.soft {
		min-height: 1lh;
		margin-top: var(--unit);
	}

	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: calc(var(--unit) * 2);
	}
</style>
