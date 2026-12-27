<script lang="ts">
	import Button from "../controls/Button.svelte";
	import Field from "../controls/Field.svelte";
	import { dateAndTime } from "../dates.ts";
	import { ServerError } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import { server, type Backup } from "../server.svelte.ts";
	import Form from "./Form.svelte";
	import Screen from "./Screen.svelte";

	const { onback }: { onback: () => void } = $props();

	// Without this step, Svelte would replace what the writer has typed at every change of the state, even if the folder stays the same.
	const usualFolder = $derived(server.state.backupFolder ?? "");
	let folder = $derived(usualFolder);
	let groups = $state.raw<{ title: string; backups: Backup[] }[]>();
	let chosen = $state.raw<Backup>();
	let usesKey = $state(false);
	let secret = $state("");

	const nameOf = (backup: Backup) => m.restore_from({ date: dateAndTime(new Date(backup.made)) });

	async function show() {
		const { backups, current } = await server.listBackups(folder);
		if (backups.length === 0) throw new ServerError("no_backups");
		const byJournal = Map.groupBy(backups, ({ journal }) => journal);
		const own = current && byJournal.get(current);
		if (own) byJournal.delete(current);
		const nameOther = (number: number) => (byJournal.size > 1 ? m.restore_number({ number }) : current ? m.restore_other() : "");
		groups = [...byJournal.values()].map((backups, i) => ({ title: nameOther(i + 1), backups }));
		if (own) groups.unshift({ title: m.restore_current(), backups: own });
	}

	async function restore(withoutUnreadable: boolean) {
		await server.restoreBackup(folder, chosen!, usesKey ? { recoveryKey: secret } : { passphrase: secret }, withoutUnreadable);
	}

	function choose(backup?: Backup) {
		chosen = backup;
		usesKey = false;
		secret = "";
	}
</script>

{#if !groups}
	<Screen title={m.restore_backup()}>
		<Form action={m.restore_show()} onsubmit={show}>
			{#snippet fields(errorOf)}
				<Field label={m.backups_folder()} required hint={m.restore_folder_hint()} error={errorOf("folder")} bind:value={folder} />
			{/snippet}
		</Form>
		<Button look="quiet" onclick={onback}>{m.back()}</Button>
	</Screen>
{:else if !chosen}
	<Screen title={m.restore_choose_title()}>
		{#each groups as { title, backups } (title)}
			{#if title}<h2>{title}</h2>{/if}
			{#each backups as backup (backup.made)}
				<Button onclick={() => choose(backup)}>{nameOf(backup)}</Button>
			{/each}
		{/each}
		<Button look="quiet" onclick={() => (groups = undefined)}>{m.back()}</Button>
	</Screen>
{:else}
	<Screen title={nameOf(chosen)} focusTitle>
		{#if server.view !== "none"}<p>{m.restore_aside({ forgot: m.locked_forgot(), aside: m.setup_aside() })}</p>{/if}
		<Form action={m.restore()} tries working={m.restore_working()} onsubmit={restore}>
			{#snippet fields(errorOf)}
				{#if usesKey}
					<Field label={m.restore_key()} required hint={m.key_hint()} error={errorOf("secret")} bind:value={secret} />
				{:else}
					<Field label={m.restore_passphrase()} type="password" required error={errorOf("secret")} bind:value={secret} />
				{/if}
				<Button look="quiet" onclick={() => ((usesKey = !usesKey), (secret = ""))}>{usesKey ? m.key_use_passphrase() : m.passphrase_use_key()}</Button>
			{/snippet}
		</Form>
		<Button look="quiet" onclick={() => choose()}>{m.back()}</Button>
	</Screen>
{/if}
