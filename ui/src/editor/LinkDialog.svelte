<script lang="ts">
	import { completeAddress, isAllowedAddress } from "../addresses.ts";
	import Button from "../controls/Button.svelte";
	import Dialog from "../controls/Dialog.svelte";
	import Field from "../controls/Field.svelte";
	import { m } from "../paraglide/messages.js";

	type Props = {
		/** The address of the link that is changed, or nothing for a new link. */
		address?: string;
		onsave: (address: string) => void;
		onremove: () => void;
		onclose: () => void;
	};

	const { address, onsave, onremove, onclose }: Props = $props();

	const id = $props.id();
	// svelte-ignore state_referenced_locally
	let typed = $state(address ?? "");
	let isWrong = $state(false);

	function save(event: SubmitEvent, close: () => void) {
		event.preventDefault();
		const complete = completeAddress(typed);
		// Chrome accepts spaces in the name of a site.
		isWrong = !typed.trim() || !isAllowedAddress(complete) || !URL.canParse(complete) || /^https?:\/\/[^/]*\s/i.test(complete);
		if (isWrong) return;
		close();
		onsave(complete);
	}
</script>

<Dialog title={m.link_title()} {onclose}>
	{#snippet children(close)}
		<form {id} onsubmit={(event) => save(event, close)}>
			<Field label={m.link_address()} error={isWrong ? m.link_invalid() : undefined} bind:value={() => typed, (now) => ((typed = now), (isWrong = false))} />
		</form>
		{#if address}<a href={address} target="_blank" rel="noopener noreferrer">{m.link_open()}</a>{/if}
	{/snippet}
	{#snippet actions(close)}
		{#if address}<Button look="danger" onclick={() => (close(), onremove())}>{m.link_remove()}</Button>{/if}
		<Button onclick={close}>{m.cancel()}</Button>
		<Button look="primary" type="submit" form={id}>{m.save()}</Button>
	{/snippet}
</Dialog>

<style>
	a {
		align-self: start;
		min-height: calc(var(--unit) * 8);
		color: var(--accent);
	}
</style>
