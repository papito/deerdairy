<script lang="ts">
	import { onMount } from "svelte";
	import Button from "../controls/Button.svelte";
	import Message from "../controls/Message.svelte";
	import { errorText } from "../errors.ts";
	import { type Entry, server } from "../server.svelte.ts";
	import Session from "./Session.svelte";

	type Props = {
		/** The entry to open. Without it, a new one is started. For another entry, make another view. */
		id?: string;
		/** The entry date of a new entry. */
		date: string;
		/** Where the writer goes back to. */
		back: string;
		/** Called when everything is saved, or when the writer has given up what cannot be saved. */
		onleave: () => void;
	};

	const { id, date, back, onleave }: Props = $props();

	let opened = $state.raw<{ entry: Pick<Entry, "date"> & Partial<Entry>; inText: boolean }>();
	let failure = $state("");

	onMount(() => {
		if (id) void open(id);
		else opened = { entry: { date }, inText: true };
	});

	async function open(id: string) {
		failure = "";
		try {
			show(await server.readEntry(id));
		} catch (error) {
			failure = errorText(error);
		}
	}

	const show = (entry: Entry, inText = false) => (opened = { entry, inText });
</script>

{#if failure}
	<div class="failure">
		<Message kind="warning">{failure}</Message>
		<Button icon="back" onclick={onleave}>{back}</Button>
	</div>
{:else if opened}
	{#key opened}
		<Session {...opened} {back} {onleave} onopen={open} onnewer={show} />
	{/key}
{/if}

<style>
	.failure {
		display: grid;
		justify-items: start;
		gap: calc(var(--unit) * 4);
	}
</style>
