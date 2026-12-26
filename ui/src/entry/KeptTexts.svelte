<script lang="ts">
	import { onMount } from "svelte";
	import Button from "../controls/Button.svelte";
	import Message from "../controls/Message.svelte";
	import { m } from "../paraglide/messages.js";
	import { type Kept, server } from "../server.svelte.ts";

	/** Tells the writer about texts from out-of-date tabs that were saved elsewhere before the journal was locked. */
	const { onopen }: { onopen: (id: string) => void } = $props();

	let all = $state.raw<Kept[]>([]);

	onMount(async () => {
		all = await server.keptTexts().catch(() => []);
	});

	function done(kept: Kept) {
		all = all.filter((other) => other !== kept);
		void server.toldAboutKept([kept]).catch(() => {});
	}
</script>

{#each all as kept (kept.pastVersion ?? kept.entry)}
	<Message>
		<p>{kept.pastVersion ? m.kept_version() : m.kept_entry()}</p>
		<div>
			<Button onclick={() => (done(kept), onopen(kept.entry))}>{m.kept_open()}</Button>
			<Button look="quiet" onclick={() => done(kept)}>{m.kept_done()}</Button>
		</div>
	</Message>
{/each}

<style>
	div {
		display: flex;
		flex-wrap: wrap;
		gap: calc(var(--unit) * 2);
		margin-top: calc(var(--unit) * 2);
	}
</style>
