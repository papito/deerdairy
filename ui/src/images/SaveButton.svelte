<script lang="ts">
	import Button from "../controls/Button.svelte";
	import { kindOf, shownName } from "../attachments.ts";
	import { m } from "../paraglide/messages.js";
	import { type Attachment, server } from "../server.svelte.ts";

	let { file, failure = $bindable() }: { file: Attachment; failure: unknown } = $props();

	async function save(event: MouseEvent) {
		event.preventDefault(); // the file can be in a link
		failure = undefined;
		try {
			await server.saveFile(file.id);
		} catch (error) {
			failure = error;
		}
	}
</script>

<Button icon="save" aria-label={m.file_save({ name: shownName(file.name) || kindOf(file) })} title={m.file_save_note()} onclick={save}>{m.save()}</Button>
