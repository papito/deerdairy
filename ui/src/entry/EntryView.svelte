<script lang="ts">
	import { onMount } from "svelte";
	import Button from "../controls/Button.svelte";
	import Message from "../controls/Message.svelte";
	import { errorText } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import { type Entry, server, type Tag } from "../server.svelte.ts";
	import Session from "./Session.svelte";

	type Props = {
		/** The entry to open. Without it, a new one is started. For another entry, make another view. */
		id?: string;
		/** The entry date of a new entry. */
		date: string;
		/** The name of the place that the writer goes back to, if it has one. */
		back?: string;
		tags: Map<string, Tag>;
		/** Called when the writer wants to go back. Ask server.writing before the view goes away. */
		onleave: () => void;
	};

	const { id, date, back, tags, onleave }: Props = $props();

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
		<Button icon="back" onclick={onleave}>{back ?? m.back()}</Button>
	</div>
{:else if opened}
	{#key opened}
		<Session {...opened} {back} {tags} {onleave} onopen={open} onnewer={show} />
	{/key}
{/if}

<style>
	.failure {
		display: grid;
		justify-items: start;
		gap: calc(var(--unit) * 4);
	}
</style>
