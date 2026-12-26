<script lang="ts">
	import type { Snippet } from "svelte";
	import Button from "../controls/Button.svelte";
	import Message from "../controls/Message.svelte";
	import { errorText } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";
	import JournalsAside from "./JournalsAside.svelte";
	import Screen from "./Screen.svelte";

	/** Shows the children with buttons to start a new journal or use one that was set aside, or the screen that a button opens. */
	const { children }: { children: Snippet<[buttons: Snippet]> } = $props();

	let step = $state<"start" | "new" | "aside">("start");
	let busy = $state(false);
	let failure = $state("");

	async function setAside() {
		if (busy) return;
		busy = true;
		failure = "";
		try {
			await server.setAside();
		} catch (error) {
			failure = errorText(error);
		}
		busy = false;
	}
</script>

{#snippet buttons()}
	<Button onclick={() => (step = "new")}>{m.new_journal()}</Button>
	{#if server.state.setAside}<Button onclick={() => (step = "aside")}>{m.setup_aside()}</Button>{/if}
{/snippet}

{#if step === "start"}
	{@render children(buttons)}
{:else if step === "new"}
	<Screen title={m.new_journal_title()} focusTitle>
		<p>{m.new_journal_text()}</p>
		{#if failure}<Message kind="warning">{failure}</Message>{/if}
		<Button look="primary" aria-disabled={busy} onclick={setAside}>{m.new_journal_confirm()}</Button>
		<Button look="quiet" onclick={() => (step = "start")}>{m.back()}</Button>
	</Screen>
{:else}
	<JournalsAside onback={() => (step = "start")} />
{/if}
