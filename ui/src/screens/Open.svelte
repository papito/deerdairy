<script lang="ts">
	import Button from "../controls/Button.svelte";
	import Message from "../controls/Message.svelte";
	import { dateAndTime } from "../dates.ts";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";
	import Damage from "./Damage.svelte";
	import Screen from "./Screen.svelte";
	import Settings from "./Settings.svelte";

	let inSettings = $state(false);
	const { lastChange, damage, newPassphraseNeeded } = $derived(server.state);
</script>

{#if server.isNew}
	<Screen title={m.setup_ready_title()}>
		<Message>{m.settings_privacy_text()}</Message>
		<Button look="primary" onclick={() => (server.isNew = false)}>{m.continue()}</Button>
	</Screen>
{:else if inSettings}
	<Settings onback={() => (inSettings = false)} />
{:else}
	<Screen title={m.open_title()}>
		{#if damage}<Damage {damage} />{/if}
		{#if newPassphraseNeeded}<p>{m.damage_passphrase()}</p>{/if}
		<p class="last-change">{lastChange ? m.open_last_change({ date: dateAndTime(new Date(lastChange)) }) : m.open_last_change_unknown()}</p>
		<Button look="primary" icon="lock" onclick={() => server.lock()}>{m.lock()}</Button>
		{#if !newPassphraseNeeded}<Button onclick={() => (inSettings = true)}>{m.settings()}</Button>{/if}
		<Button look="quiet" onclick={() => server.quit()}>{m.quit()}</Button>
	</Screen>
{/if}

<style>
	.last-change {
		text-wrap: balance;
	}
</style>
