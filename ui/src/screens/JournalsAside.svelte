<script lang="ts">
	import Button from "../controls/Button.svelte";
	import Message from "../controls/Message.svelte";
	import { day } from "../dates.ts";
	import { errorText } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";
	import Screen from "./Screen.svelte";

	const { onback }: { onback: () => void } = $props();

	if (server.notice === "aside") server.notice = undefined; // it names the same folder

	let busy = $state(false);
	let failure = $state("");

	/** The name is the day when the journal was set aside. If there are several from one day, a number follows. */
	function textOf(name: string) {
		const [, date, number] = /^(\d{4}-\d\d-\d\d)(?: \((\d+)\))?$/.exec(name) ?? [];
		if (!date || Number.isNaN(Date.parse(date))) return m.aside_switch_name({ name });
		return number ? m.aside_switch_number({ date: day(date), number }) : m.aside_switch({ date: day(date) });
	}

	async function choose(name: string) {
		if (busy) return;
		busy = true;
		failure = "";
		try {
			await server.switchTo(name);
		} catch (error) {
			failure = errorText(error);
		}
		busy = false;
	}
</script>

<Screen title={m.aside_title()} focusTitle>
	<p>{m.aside_text()} <span translate="no">{server.state.setAside?.folder}</span></p>
	{#if server.view !== "none"}<p>{m.aside_switch_text()}</p>{/if}
	{#if failure}<Message kind="warning">{failure}</Message>{/if}
	{#each server.state.setAside?.names ?? [] as name (name)}
		<Button aria-disabled={busy} onclick={() => choose(name)}>{textOf(name)}</Button>
	{/each}
	<Button look="quiet" onclick={onback}>{m.back()}</Button>
</Screen>
