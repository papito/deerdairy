<script lang="ts">
	import Button from "../controls/Button.svelte";
	import Message from "../controls/Message.svelte";
	import { errorText } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";
	import Form from "./Form.svelte";
	import JournalsAside from "./JournalsAside.svelte";
	import NewPassphraseFields from "./NewPassphraseFields.svelte";
	import NewRecoveryKey from "./NewRecoveryKey.svelte";
	import Restore from "./Restore.svelte";
	import Screen from "./Screen.svelte";

	let step = $state<"passphrase" | "key" | "skip" | "aside" | "restore">("passphrase");
	let passphrase = $state("");
	let repeated = $state("");
	let busy = $state(false);
	let failure = $state("");

	async function choose() {
		await server.checkNewPassphrase(passphrase, repeated);
		step = "key";
	}

	async function createWithoutKey(event: MouseEvent) {
		if (busy || event.detail > 1) return; // the second half of a double click on Skip is not a decision
		busy = true;
		failure = "";
		try {
			await server.createJournal(passphrase);
		} catch (error) {
			failure = errorText(error);
		}
		busy = false;
	}
</script>

{#if step === "passphrase"}
	<Screen title={m.setup_title()} focusTitle>
		<ul>
			<li>{m.setup_only()}</li>
			<li>{m.setup_no_reset()}</li>
			<li>{m.setup_backups()}</li>
		</ul>
		<Form action={m.continue()} onsubmit={choose}>
			{#snippet fields(errorOf)}
				<NewPassphraseFields {errorOf} bind:passphrase bind:repeated />
			{/snippet}
		</Form>
		<Button look="quiet" onclick={() => (step = "restore")}>{m.restore_backup()}</Button>
		{#if server.state.setAside}
			<Button look="quiet" onclick={() => (step = "aside")}>{m.setup_aside()}</Button>
		{/if}
		<Button look="quiet" onclick={() => server.quit()}>{m.quit()}</Button>
	</Screen>
{:else if step === "key"}
	<NewRecoveryKey
		action={m.setup_create()}
		onfinish={(recoveryKey) => server.createJournal(passphrase, recoveryKey)}
		onskip={() => (step = "skip")}
		onback={() => (step = "passphrase")}
	/>
{:else if step === "skip"}
	<Screen title={m.key_skip_title()} focusTitle>
		<p>{m.key_skip_text()}</p>
		{#if failure}<Message kind="warning">{failure}</Message>{/if}
		<Button look="primary" onclick={() => (step = "key")}>{m.key_skip_back()}</Button>
		<Button look="danger" aria-disabled={busy} onclick={createWithoutKey}>{m.key_skip_confirm()}</Button>
	</Screen>
{:else if step === "aside"}
	<JournalsAside onback={() => (step = "passphrase")} />
{:else}
	<Restore onback={() => (step = "passphrase")} />
{/if}
