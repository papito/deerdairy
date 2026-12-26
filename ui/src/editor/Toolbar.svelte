<script lang="ts">
	import Button from "../controls/Button.svelte";
	import { m } from "../paraglide/messages.js";
	import type { Action, Format } from "./editor.ts";

	type Props = {
		format?: Format;
		onaction: (action: Action) => void;
		onlink: () => void;
		onescape: () => void;
	};

	const { format, onaction, onlink, onescape }: Props = $props();

	type Tool = { name: Action | "link"; label: string; keys: string; isActive?: boolean; isInline?: boolean };

	const block = $derived(format?.block);
	const groups: Tool[][] = $derived([
		[
			{ name: "heading1", label: m.format_heading_1(), keys: "Mod+Alt+1", isActive: format?.headingLevel === 1 },
			{ name: "heading2", label: m.format_heading_2(), keys: "Mod+Alt+2", isActive: format?.headingLevel === 2 },
			{ name: "heading3", label: m.format_heading_3(), keys: "Mod+Alt+3", isActive: format?.headingLevel === 3 },
		],
		[
			{ name: "bold", label: m.format_bold(), keys: "Mod+B", isActive: format?.strong, isInline: true },
			{ name: "italic", label: m.format_italic(), keys: "Mod+I", isActive: format?.emphasis, isInline: true },
			{ name: "strikethrough", label: m.format_strikethrough(), keys: "Mod+Alt+X", isActive: format?.strikethrough, isInline: true },
			{ name: "code", label: m.format_code(), keys: "Mod+E", isActive: format?.inlineCode, isInline: true },
			{ name: "link", label: m.format_link(), keys: "Mod+K", isActive: !!format?.link, isInline: true },
		],
		[
			{ name: "bulletList", label: m.format_bullet_list(), keys: "Mod+Alt+8", isActive: format?.list === "bullet" && !format.isTask },
			{ name: "orderedList", label: m.format_ordered_list(), keys: "Mod+Alt+7", isActive: format?.list === "ordered" && !format.isTask },
			{ name: "taskList", label: m.format_task_list(), keys: "Mod+Alt+9", isActive: format?.isTask },
		],
		[
			{ name: "quote", label: m.format_quote(), keys: "Mod+Shift+B", isActive: format?.blockquote },
			{ name: "codeBlock", label: m.format_code_block(), keys: "Mod+Alt+C", isActive: block === "code_block" },
			{ name: "divider", label: m.format_divider(), keys: "" },
		],
	]);

	const isOff = (isInline?: boolean) => isInline && block === "code_block";

	let current = $state<Tool["name"]>("heading1"); // Tab reaches only this one, and the arrow keys the others
	const isMac = navigator.platform.startsWith("Mac");

	function shown(keys: string) {
		if (!isMac) return keys.replace("Mod", "Ctrl");
		const symbols: Record<string, string> = { Mod: "⌘", Alt: "⌥", Shift: "⇧" };
		return keys.split("+").map((key) => symbols[key] ?? key).join("");
	}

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
	{#each groups as tools, i (i)}
		<span>
			{#each tools as { name, label, keys, isActive, isInline } (name)}
				<Button
					look="quiet"
					icon={name}
					{label}
					title={keys ? `${label} ${m.format_keys({ keys: shown(keys) })}` : label}
					tabindex={name === current ? 0 : -1}
					aria-pressed={name === "divider" || name === "link" ? undefined : !!isActive}
					aria-disabled={isOff(isInline) || undefined}
					onfocus={() => (current = name)}
					onmousedown={(event) => event.preventDefault()}
					onclick={() => !isOff(isInline) && (name === "link" ? onlink() : onaction(name))}
				/>
			{/each}
		</span>
	{/each}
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
</style>
