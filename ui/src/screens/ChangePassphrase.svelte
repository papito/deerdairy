<script lang="ts">
	import Button from "../controls/Button.svelte";
	import Field from "../controls/Field.svelte";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";
	import DeleteOlderButton from "./DeleteOlderButton.svelte";
	import Form from "./Form.svelte";
	import NewPassphraseFields from "./NewPassphraseFields.svelte";
	import Result from "./Result.svelte";
	import Screen from "./Screen.svelte";

	const { hasRecoveryKey, onback }: { hasRecoveryKey: boolean; onback: () => void } = $props();

	let usesKey = $state(false);
	let isChanged = $state(false);
	let current = $state("");
	let passphrase = $state("");
	let repeated = $state("");

	async function change() {
		await server.checkNewPassphrase(passphrase, repeated);
		await server.changePassphrase(passphrase, usesKey ? { recoveryKey: current } : { passphrase: current });
		current = passphrase = repeated = "";
		isChanged = true;
	}
</script>

{#if isChanged}
	<Result title={m.passphrase_changed_title()} ondone={onback}>
		<p>{m.passphrase_changed_text()}</p>
		<DeleteOlderButton />
	</Result>
{:else}
	<Screen title={m.passphrase_change()}>
		<Form action={m.passphrase_change()} tries working={m.passphrase_changing()} onsubmit={change}>
			{#snippet fields(errorOf)}
				{#if usesKey}
					<Field label={m.key()} required hint={m.key_hint()} error={errorOf("secret")} bind:value={current} />
				{:else}
					<Field label={m.passphrase_current()} type="password" required error={errorOf("secret")} bind:value={current} />
				{/if}
				{#if hasRecoveryKey}
					<Button look="quiet" onclick={() => ((usesKey = !usesKey), (current = ""))}>
						{usesKey ? m.key_use_passphrase() : m.passphrase_use_key()}
					</Button>
				{/if}
				<NewPassphraseFields {errorOf} bind:passphrase bind:repeated />
			{/snippet}
		</Form>
		<Button look="quiet" onclick={onback}>{m.back()}</Button>
	</Screen>
{/if}
