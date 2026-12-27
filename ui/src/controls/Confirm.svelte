<script lang="ts">
	import type { Snippet } from "svelte";
	import { m } from "../paraglide/messages.js";
	import Button from "./Button.svelte";
	import Dialog from "./Dialog.svelte";
	import Failure from "./Failure.svelte";

	type Props = {
		title: string;
		/** What the button does. Without it, there is only something to read. */
		action?: string;
		look?: "primary" | "danger";
		isWide?: boolean;
		/** The dialog closes when this is done, or shows why it failed. */
		onconfirm: (withoutUnreadable: boolean) => Promise<void>;
		onclose: () => void;
		children: Snippet;
	};

	const { title, action, look = "primary", isWide, onconfirm, onclose, children: text }: Props = $props();

	let failure = $state.raw<unknown>();
	let isBusy = $state(false);

	async function confirm(close: () => void, withoutUnreadable = false) {
		if (isBusy) return;
		isBusy = true;
		failure = undefined;
		try {
			await onconfirm(withoutUnreadable);
			close();
		} catch (error) {
			failure = error;
		}
		isBusy = false;
	}
</script>

<Dialog {title} {onclose} {isWide} {isBusy}>
	{#snippet children(close)}
		{@render text()}
		{#if failure}<Failure error={failure} onwithout={() => confirm(close, true)} />{/if}
		<p class="soft" role="status">{isBusy ? m.working() : ""}</p>
	{/snippet}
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
