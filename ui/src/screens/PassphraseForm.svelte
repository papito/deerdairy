<script lang="ts">
	import Button from "../controls/Button.svelte";
	import Field from "../controls/Field.svelte";
	import { errorText } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";

	type Props = { hint?: string; action: string; onsubmit: (passphrase: string) => Promise<void> };

	const { hint, action, onsubmit }: Props = $props();

	let passphrase = $state("");
	let error = $state("");
	let busy = $state(false);

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		if (busy) return;
		busy = true;
		error = "";
		try {
			await onsubmit(passphrase);
		} catch (failure) {
			error = errorText(failure);
		}
		busy = false;
	}
</script>

<form onsubmit={submit} aria-busy={busy}>
	<Field label={m.passphrase()} type="password" required {hint} {error} bind:value={passphrase} />
	<Button look="primary" type="submit">{action}</Button>
	<Button look="quiet" onclick={() => server.quit()}>{m.quit()}</Button>
</form>

<style>
	form {
		display: flex;
		flex-direction: column;
		gap: calc(var(--unit) * 4);
	}
</style>
