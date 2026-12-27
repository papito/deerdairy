<script lang="ts">
	import { onMount } from "svelte";
	import Button from "../controls/Button.svelte";
	import Message from "../controls/Message.svelte";
	import { dateAndTime } from "../dates.ts";
	import { errorText, ServerError } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";
	import BackupFolder from "./BackupFolder.svelte";
	import BackupPlace from "./BackupPlace.svelte";
	import DeleteOlderButton from "./DeleteOlderButton.svelte";
	import FoundDamage from "./FoundDamage.svelte";

	const isDamaged = !!server.state.damage;

	let isBackingUp = $state(false);
	let isBackedUp = $state(false);
	let backupFailure = $state("");
	const backups = $derived(server.backups);
	const folder = $derived(backups ? backups.folder : server.state.chosenBackupFolder);
	const problem = $derived(backups?.problem ? errorText(new ServerError(backups.problem)) : "");

	let isChecked = $state(false);
	let checkFailure = $state("");
	const { finished, database, attachments } = $derived(server.check ?? {});
	const checkStatus = $derived(server.isChecking ? m.check_working() : isChecked && !database && !attachments ? m.check_fine() : "");

	// When a page gets shorter at its end, browsers scroll it, and a click can miss its button. So the results never get less room.
	let room = $state<DOMRectReadOnly>();

	onMount(() => {
		server.loadBackups().catch((error) => (backupFailure = errorText(error)));
		if (!isDamaged) server.loadCheck().catch((error) => (checkFailure = errorText(error)));
	});

	function showSuccess() {
		backupFailure = "";
		isBackedUp = true;
	}

	async function run(action: () => Promise<void>) {
		if (isBackingUp) return;
		isBackingUp = true;
		isBackedUp = false;
		backupFailure = "";
		try {
			await action();
			showSuccess();
		} catch (error) {
			const text = errorText(error);
			if (text !== problem) backupFailure = text;
		}
		isBackingUp = false;
	}

	async function check() {
		if (server.isChecking) return;
		isChecked = false;
		checkFailure = "";
		try {
			await server.checkNow();
			isChecked = true;
		} catch (error) {
			checkFailure = errorText(error);
		}
	}
</script>

<h2>{m.backups()}</h2>
<BackupPlace {folder} />
{#if isDamaged}
	<p>{m.backups_damage()}</p>
{:else}
	<BackupFolder onfinish={showSuccess} />
	{#if folder}
		<Button aria-disabled={isBackingUp} onclick={() => run(() => server.useBackupFolder(""))}>{m.backups_folder_none()}</Button>
	{/if}
	<DeleteOlderButton />

	<h2>{m.backups_and_check()}</h2>
	<p>{m.check_text()}</p>
	<Button aria-disabled={isBackingUp} onclick={() => run(() => server.backUp())}>{m.backups_now()}</Button>
	<Button aria-disabled={server.isChecking} onclick={check}>{m.check_now()}</Button>
{/if}
<div class="results" bind:contentRect={room} style:min-height={room && `${room.height}px`}>
	<FoundDamage />
	{#if problem && !isBackingUp}<Message kind="warning">{problem}</Message>{/if}
	{#if backupFailure}<Message kind="warning">{backupFailure}</Message>{/if}
	{#if backups}
		<p>{backups.last ? m.backups_last({ date: dateAndTime(new Date(backups.last)) }) : m.backups_none()}</p>
	{:else if !backupFailure}
		<p class="soft">{m.working()}</p>
	{/if}
	{#if !isDamaged}
		<p class="soft" role="status">{isBackingUp || backups?.running ? m.backups_working() : isBackedUp ? m.backups_done() : ""}</p>
		{#if checkFailure}<Message kind="warning">{checkFailure}</Message>{/if}
		{#if finished}<p>{m.check_last({ date: dateAndTime(new Date(finished)) })}</p>{/if}
		<p class="soft" role="status">{checkStatus}</p>
	{/if}
</div>

<style>
	.results {
		overflow-anchor: none; /* otherwise browsers scroll to keep one of the results still when another one disappears */
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		align-content: start;
		gap: calc(var(--unit) * 4);
	}

	[role="status"]:empty {
		display: none;
	}
</style>
