<script lang="ts">
	import { onMount } from "svelte";
	import Button from "../controls/Button.svelte";
	import Message from "../controls/Message.svelte";
	import { dateAndTime } from "../dates.ts";
	import { errorText } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";
	import FoundDamage from "./FoundDamage.svelte";

	let isDone = $state(false);
	let failure = $state("");
	const { finished, database, attachments } = $derived(server.check ?? {});
	const status = $derived(server.isChecking ? m.check_working() : isDone && !database && !attachments ? m.check_fine() : "");

	onMount(() => {
		server.loadCheck().catch((error) => (failure = errorText(error)));
	});

	async function check() {
		if (server.isChecking) return;
		isDone = false;
		failure = "";
		try {
			await server.checkNow();
			isDone = true;
		} catch (error) {
			failure = errorText(error);
		}
	}
</script>

<h2>{m.check_title()}</h2>
<p>{m.check_text()}</p>
{#if finished}<p>{m.check_last({ date: dateAndTime(new Date(finished)) })}</p>{/if}
<FoundDamage />
{#if failure}<Message kind="warning">{failure}</Message>{/if}
<p class="soft" role="status">{status}</p>
<Button aria-disabled={server.isChecking} onclick={check}>{m.check_now()}</Button>

<style>
	[role="status"]:empty {
		display: none;
	}
</style>
