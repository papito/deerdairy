<script lang="ts">
	import Field from "../controls/Field.svelte";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";
	import Form from "./Form.svelte";

	const { onfinish }: { onfinish: () => void } = $props();

	const { platform } = navigator;
	const example = platform.startsWith("Win") ? "D:\\Backups" : platform.startsWith("Mac") ? "/Volumes/Backups" : "/media/backups";
	let folder = $state("");

	async function choose() {
		await server.useBackupFolder(folder);
		folder = "";
		onfinish();
	}
</script>

<Form action={m.backups_folder_use()} working={m.backups_working()} onsubmit={choose}>
	{#snippet fields(errorOf)}
		<Field label={m.backups_folder()} required hint={m.backups_folder_hint({ example })} error={errorOf("folder")} bind:value={folder} />
	{/snippet}
</Form>
