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

	let isBusy = $state(false);
	let isDone = $state(false);
	let failure = $state("");
	const backups = $derived(server.backups);
	const problem = $derived(backups?.problem ? errorText(new ServerError(backups.problem)) : "");

	onMount(() => {
		server.loadBackups().catch((error) => (failure = errorText(error)));
	});

	function showSuccess() {
		failure = "";
		isDone = true;
	}

	async function run(action: () => Promise<void>) {
		if (isBusy) return;
		isBusy = true;
		isDone = false;
		failure = "";
		try {
			await action();
			showSuccess();
		} catch (error) {
			const text = errorText(error);
			if (text !== problem) failure = text;
		}
		isBusy = false;
	}
</script>

<h2>{m.backups()}</h2>
{#if backups}
	<BackupPlace folder={backups.folder} />
	{#if problem && !isBusy}<Message kind="warning">{problem}</Message>{/if}
	<p>{backups.last ? m.backups_last({ date: dateAndTime(new Date(backups.last)) }) : m.backups_none()}</p>
{:else if !failure}
	<p class="soft">{m.working()}</p>
{/if}
{#if failure}<Message kind="warning">{failure}</Message>{/if}
{#if server.state.damage}
	<p>{m.backups_damage()}</p>
{:else if backups}
	<p class="soft" role="status">{isBusy || backups.running ? m.backups_working() : isDone ? m.backups_done() : ""}</p>
	<Button aria-disabled={isBusy} onclick={() => run(() => server.backUp())}>{m.backups_now()}</Button>
	<BackupFolder onfinish={showSuccess} />
	{#if backups.folder}
		<Button aria-disabled={isBusy} onclick={() => run(() => server.useBackupFolder(""))}>{m.backups_folder_none()}</Button>
	{/if}
	<DeleteOlderButton />
{/if}

<style>
	[role="status"]:empty {
		display: none;
	}
</style>
