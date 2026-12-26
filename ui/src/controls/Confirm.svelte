<script lang="ts">
	import type { Snippet } from "svelte";
	import { errorText } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import Button from "./Button.svelte";
	import Dialog from "./Dialog.svelte";
	import Message from "./Message.svelte";

	type Props = {
		title: string;
		/** What the button does. Without it, there is only something to read. */
		action?: string;
		look?: "primary" | "danger";
		isWide?: boolean;
		/** The dialog closes when this is done, or shows why it failed. */
		onconfirm: () => Promise<void>;
		onclose: () => void;
		children: Snippet;
	};

	const { title, action, look = "primary", isWide, onconfirm, onclose, children }: Props = $props();

	let failure = $state("");
	let isBusy = $state(false);

	async function confirm(close: () => void) {
		if (isBusy) return;
		isBusy = true;
		failure = "";
		try {
			await onconfirm();
			close();
		} catch (error) {
			failure = errorText(error);
		}
		isBusy = false;
	}
</script>

<Dialog {title} {onclose} {isWide} {isBusy}>
	{@render children()}
	{#if failure}<Message kind="warning">{failure}</Message>{/if}
	<p class="soft" role="status">{isBusy ? m.working() : ""}</p>
	{#snippet actions(close)}
		<Button aria-disabled={isBusy} onclick={() => isBusy || close()}>{action && !isWide ? m.cancel() : m.close()}</Button>
		{#if action}<Button {look} aria-disabled={isBusy} onclick={() => confirm(close)}>{action}</Button>{/if}
	{/snippet}
</Dialog>

<style>
	[role="status"]:empty {
		display: none;
	}
</style>
