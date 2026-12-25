<script lang="ts">
	import Button from "../controls/Button.svelte";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";
	import Form from "./Form.svelte";
	import NewPassphraseFields from "./NewPassphraseFields.svelte";
	import NewRecoveryKey from "./NewRecoveryKey.svelte";
	import Result from "./Result.svelte";
	import Screen from "./Screen.svelte";

	let step = $state<"choose" | "changed" | "unclear" | "key" | "replaced">("choose");
	let passphrase = $state("");
	let repeated = $state("");

	async function change() {
		await server.checkNewPassphrase(passphrase, repeated);
		try {
			await server.changePassphrase(passphrase);
			step = "changed";
		} catch (error) {
			if (!(await server.hasNewPassphrase())) throw error;
			step = "unclear";
		}
		passphrase = repeated = "";
	}

	async function replaceKey(recoveryKey: string, current: string) {
		await server.setRecoveryKey(current, recoveryKey);
		step = "replaced";
	}
</script>

{#if step === "choose"}
	<Screen title={m.new_passphrase_title()} focusTitle>
		<p>{m.new_passphrase_text()}</p>
		<Form action={m.passphrase_change()} working={m.passphrase_changing()} onsubmit={change}>
			{#snippet fields(errorOf)}
				<NewPassphraseFields {errorOf} bind:passphrase bind:repeated />
			{/snippet}
		</Form>
		<Button look="quiet" icon="lock" onclick={() => server.lock()}>{m.lock()}</Button>
		<Button look="quiet" onclick={() => server.quit()}>{m.quit()}</Button>
	</Screen>
{:else if step === "changed"}
	<Screen title={m.passphrase_changed_title()}>
		<p>{m.passphrase_changed_text()}</p>
		<p>{m.new_passphrase_key_text()}</p>
		<Button onclick={() => (step = "key")}>{m.settings_key_replace()}</Button>
		<Button look="primary" onclick={() => server.refresh()}>{m.new_passphrase_keep_key()}</Button>
	</Screen>
{:else if step === "unclear"}
	<Result title={m.new_passphrase_unclear_title()} ondone={() => server.refresh()}><p>{m.new_passphrase_unclear_text()}</p></Result>
{:else if step === "key"}
	<NewRecoveryKey
		action={m.settings_key_replace()}
		asksPassphrase
		working={m.passphrase_changing()}
		onfinish={replaceKey}
		onback={() => (step = "changed")}
	/>
{:else}
	<Result title={m.key_made_title()} ondone={() => server.refresh()}><p>{m.key_replaced_text()}</p></Result>
{/if}
