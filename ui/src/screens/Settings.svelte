<script lang="ts">
	import Button from "../controls/Button.svelte";
	import Field from "../controls/Field.svelte";
	import Message from "../controls/Message.svelte";
	import Select from "../controls/Select.svelte";
	import { errorText } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import { server, type Settings } from "../server.svelte.ts";
	import ChangePassphrase from "./ChangePassphrase.svelte";
	import Form from "./Form.svelte";
	import NewRecoveryKey from "./NewRecoveryKey.svelte";
	import Result from "./Result.svelte";
	import Screen from "./Screen.svelte";

	const { onback }: { onback: () => void } = $props();

	let step = $state<"list" | "passphrase" | "new_key" | "key_made" | "check_key" | "key_checked" | "remove_key" | "key_removed">("list");
	let settings = $state<Settings>();
	let failure = $state("");
	let saved = $state(false);
	let typed = $state(""); // a passphrase or recovery key
	let newKey = $state<NewRecoveryKey>()!;
	const isDamaged = !!server.state.damage;

	$effect(() => {
		if (step === "list") void load();
	});

	async function load() {
		typed = failure = "";
		saved = false;
		try {
			settings = await server.settings();
		} catch (error) {
			failure = errorText(error);
		}
	}

	async function save() {
		failure = "";
		saved = false;
		try {
			await server.changeSettings({ lockAfterMinutes: settings!.lockAfterMinutes });
			saved = true;
		} catch (error) {
			await load();
			failure = errorText(error);
		}
	}

	async function check() {
		await server.checkRecoveryKey(typed);
		step = "key_checked";
	}

	async function replaceKey(recoveryKey: string, passphrase: string) {
		await server.setRecoveryKey(passphrase, recoveryKey);
		step = "key_made";
	}

	async function removeKey() {
		await server.removeRecoveryKey(typed);
		step = "key_removed";
	}

	const showList = () => (step = "list");

	/** Does the same as the Back button on the screen. */
	export function goBackWithin() {
		if (step === "list") return false;
		if (step === "new_key") newKey.goBack();
		else showList();
		return true;
	}
</script>

{#if step === "list"}
	<Screen title={m.settings()} focusTitle>
		{#if isDamaged}<Message kind="warning">{m.settings_damage()}</Message>{/if}
		{#if failure}<Message kind="warning">{failure}</Message>{/if}
		{#if settings}
			{#if !isDamaged}
				<h2>{m.passphrase()}</h2>
				<Button onclick={() => (step = "passphrase")}>{m.passphrase_change()}</Button>
			{/if}
			<h2>{m.key()}</h2>
			<p>{settings.hasRecoveryKey ? m.settings_key_exists() : m.settings_key_missing()}</p>
			{#if settings.hasRecoveryKey}<Button onclick={() => (step = "check_key")}>{m.settings_key_check()}</Button>{/if}
			{#if !isDamaged}
				<Button onclick={() => (step = "new_key")}>
					{settings.hasRecoveryKey ? m.settings_key_replace() : m.settings_key_make()}
				</Button>
				{#if settings.hasRecoveryKey}
					<Button look="danger" onclick={() => (step = "remove_key")}>{m.settings_key_remove()}</Button>
				{/if}
			{/if}
			<h2>{m.settings_lock_title()}</h2>
			<Select
				label={m.settings_lock()}
				choices={settings.lockChoices.map((minutes) => ({ value: minutes, text: m.settings_lock_choice({ minutes }) }))}
				disabled={isDamaged}
				onchange={save}
				bind:value={settings.lockAfterMinutes}
			/>
			<div class="soft" role="status">{saved ? m.settings_saved() : ""}</div>
			<h2>{m.settings_privacy_title()}</h2>
			<p>{m.settings_privacy_text()}</p>
		{/if}
		<Button look="quiet" onclick={onback}>{m.back()}</Button>
	</Screen>
{:else if step === "passphrase"}
	<ChangePassphrase hasRecoveryKey={!!settings?.hasRecoveryKey} onback={showList} />
{:else if step === "new_key"}
	<NewRecoveryKey
		action={settings?.hasRecoveryKey ? m.settings_key_replace() : m.settings_key_make()}
		asksPassphrase
		working={m.passphrase_changing()}
		onfinish={replaceKey}
		onback={showList}
		bind:this={newKey}
	/>
{:else if step === "key_made"}
	<Result title={m.key_made_title()} ondone={showList}>
		<p>{settings?.hasRecoveryKey ? m.key_replaced_text() : m.key_made_text()}</p>
	</Result>
{:else if step === "check_key"}
	<Screen title={m.key_check_title()}>
		<Form action={m.key_check()} tries onsubmit={check}>
			{#snippet fields(errorOf)}
				<Field label={m.key()} required hint={m.key_hint()} error={errorOf("secret")} bind:value={typed} />
			{/snippet}
		</Form>
		<Button look="quiet" onclick={showList}>{m.back()}</Button>
	</Screen>
{:else if step === "key_checked"}
	<Result title={m.key_checked_title()} ondone={showList}><p>{m.key_checked_text()}</p></Result>
{:else if step === "remove_key"}
	<Screen title={m.key_remove_title()} focusTitle>
		<p>{m.key_remove_text()}</p>
		<Form action={m.settings_key_remove()} look="danger" tries working={m.passphrase_changing()} onsubmit={removeKey}>
			{#snippet fields(errorOf)}
				<Field label={m.passphrase_current()} type="password" required error={errorOf("secret")} bind:value={typed} />
			{/snippet}
		</Form>
		<Button look="quiet" onclick={showList}>{m.back()}</Button>
	</Screen>
{:else}
	<Result title={m.key_removed_title()} ondone={showList}><p>{m.key_removed_text()}</p></Result>
{/if}

<style>
	[role="status"]:empty {
		display: none;
	}
</style>
