<script lang="ts">
	import { untrack, type Snippet } from "svelte";
	import Button from "../controls/Button.svelte";
	import Failure from "../controls/Failure.svelte";
	import { errorText, ServerError } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";

	type Props = {
		action: string;
		onsubmit: (withoutUnreadable: boolean) => Promise<void>;
		look?: "primary" | "danger";
		/** The form contains a passphrase or recovery key that the server checks, so the writer may have to wait between tries. */
		tries?: boolean;
		/** Shown while the server works on something slow. */
		working?: string;
		/** Gets a function that returns the error of a field by its name. */
		fields: Snippet<[errorOf: (field: string) => string]>;
	};

	const { action, onsubmit, look = "primary", tries, working, fields }: Props = $props();

	let failure = $state.raw<ServerError>();
	let busy = $state(false);
	let spoken = $state("");
	const waits = $derived(!!tries && server.wait > 0);

	$effect(() => {
		if (waits) {
			spoken = m.wait({ seconds: untrack(() => server.wait) }); // not again every second
			return () => (spoken = m.wait_over());
		}
	});

	const shownFields = new Set<string>();
	const errorOf = (field: string) => {
		shownFields.add(field);
		return failure?.field === field ? errorText(failure) : "";
	};

	async function submit(withoutUnreadable = false) {
		if (busy || waits) return;
		busy = true;
		failure = undefined;
		try {
			await onsubmit(withoutUnreadable);
		} catch (error) {
			failure = error instanceof ServerError ? error : new ServerError("");
		}
		busy = false;
	}
</script>

<form onsubmit={(event) => (event.preventDefault(), submit())} aria-busy={busy}>
	{@render fields(errorOf)}
	{#if failure && !shownFields.has(failure.field)}<Failure error={failure} onwithout={() => submit(true)} />{/if}
	<p class="screen-reader-only" role="status">{busy && working ? working : spoken}</p>
	{#if busy && working}
		<p class="soft" aria-hidden="true">{working}</p>
	{:else if waits}
		<p class="soft" aria-hidden="true">{m.wait({ seconds: server.wait })}</p>
	{/if}
	<Button {look} type="submit" aria-disabled={busy || waits}>{action}</Button>
</form>

<style>
	form {
		display: flex;
		flex-direction: column;
		gap: calc(var(--unit) * 4);
	}
</style>
