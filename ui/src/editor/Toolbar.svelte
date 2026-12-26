<script lang="ts">
	import Button from "../controls/Button.svelte";
	import { showKeys } from "../keys.ts";
	import { m } from "../paraglide/messages.js";
	import type { Action, Format } from "./editor.ts";
	import { type Tool, tools } from "./tools.ts";

	type Props = {
		format?: Format;
		status?: string;
		onaction: (action: Action) => void;
		onlink: () => void;
		onescape: () => void;
	};

	const { format, status, onaction, onlink, onescape }: Props = $props();

	const block = $derived(format?.block);
	/** Tools that do something once, such as the divider, are not here. */
	const active: Partial<Record<Tool["name"], boolean>> = $derived({
		heading1: format?.headingLevel === 1,
		heading2: format?.headingLevel === 2,
		heading3: format?.headingLevel === 3,
		bold: !!format?.strong,
		italic: !!format?.emphasis,
		strikethrough: !!format?.strikethrough,
		code: !!format?.inlineCode,
		bulletList: format?.list === "bullet" && !format.isTask,
		orderedList: format?.list === "ordered" && !format.isTask,
		taskList: !!format?.isTask,
		quote: !!format?.blockquote,
		codeBlock: block === "code_block",
	});

	const isOff = (isInline?: boolean) => isInline && block === "code_block";

	let current = $state<Tool["name"]>("heading1"); // Tab reaches only this one, and the arrow keys the others

	function move(event: KeyboardEvent & { currentTarget: HTMLElement }) {
		const buttons = [...event.currentTarget.querySelectorAll("button")];
		const at = buttons.indexOf(event.target as HTMLButtonElement);
		const forward = getComputedStyle(event.currentTarget).direction === "rtl" ? "ArrowLeft" : "ArrowRight";
		const next =
			event.key === "Home" ? 0
			: event.key === "End" ? -1
			: event.key === forward ? (at + 1) % buttons.length
			: ["ArrowLeft", "ArrowRight"].includes(event.key) ? at - 1
			: undefined;
		if (event.key === "Escape") onescape();
		else if (next === undefined) return;
		else buttons.at(next)!.focus();
		event.preventDefault();
	}
</script>

<div role="toolbar" tabindex="-1" aria-label={m.format_title()} onkeydown={move}>
	{#each tools as group, i (i)}
		<span>
			{#each group as { name, label, keys, isInline } (name)}
				<Button
					look="quiet"
					icon={name}
					label={label()}
					title={keys ? `${label()} ${m.format_keys({ keys: showKeys(keys) })}` : label()}
					tabindex={name === current ? 0 : -1}
					aria-pressed={active[name]}
					aria-disabled={isOff(isInline) || undefined}
					onfocus={() => (current = name)}
					onmousedown={(event) => event.preventDefault()}
					onclick={() => !isOff(isInline) && (name === "link" ? onlink() : onaction(name))}
				/>
			{/each}
		</span>
	{/each}
	{#if status}<span class="status">{status}</span>{/if}
</div>

<style>
	div,
	span {
		display: flex;
		flex-wrap: wrap;
	}

	div {
		position: sticky;
		top: 0;
		z-index: 1;
		gap: calc(var(--unit) * 1) calc(var(--unit) * 3);
		margin-inline: calc(var(--unit) * -2);
		padding-block: var(--unit);
		background: var(--page);
		color: var(--ink-soft);
	}

	.status {
		align-self: center;
		margin-inline: auto calc(var(--unit) * 2);
		font-size: var(--small-size);
	}
</style>
