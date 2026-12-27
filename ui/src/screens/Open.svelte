<script lang="ts">
	import Browse from "../browse/Browse.svelte";
	import Button from "../controls/Button.svelte";
	import Message from "../controls/Message.svelte";
	import { dateAndTime } from "../dates.ts";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";
	import BackupFolder from "./BackupFolder.svelte";
	import BackupPlace from "./BackupPlace.svelte";
	import Damage from "./Damage.svelte";
	import Screen from "./Screen.svelte";

	const { lastChange, damage, newPassphraseNeeded } = $derived(server.state);

	const isNew = $derived(server.isNew && !damage);
	let hasDecidedOnBackups = $state(false);
	const decideOnBackups = () => (hasDecidedOnBackups = true);
	const backupFolder = $derived(server.backups ? server.backups.folder : server.state.chosenBackupFolder);
</script>

{#if isNew && !hasDecidedOnBackups}
	<Screen title={m.backups_setup_title()} focusTitle>
		<BackupPlace folder={backupFolder} />
		<BackupFolder onfinish={decideOnBackups} />
		<Button look="quiet" onclick={decideOnBackups}>{backupFolder ? m.continue() : m.backups_later()}</Button>
	</Screen>
{:else if isNew}
	<Screen title={m.setup_ready_title()}>
		<Message>{m.settings_privacy_text()}</Message>
		<Button look="primary" onclick={() => (server.isNew = false)}>{m.continue()}</Button>
	</Screen>
{:else if newPassphraseNeeded}
	<Screen title={m.open_title()}>
		{#if damage}<Damage {damage} />{/if}
		<p>{m.damage_passphrase()}</p>
		<p>{lastChange ? m.open_last_change({ date: dateAndTime(new Date(lastChange)) }) : m.open_last_change_unknown()}</p>
		<Button icon="lock" onclick={() => server.lock()}>{m.lock()}</Button>
		<Button look="quiet" onclick={() => server.quit()}>{m.quit()}</Button>
	</Screen>
{:else}
	<Browse />
{/if}
