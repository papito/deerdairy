<script lang="ts">
	import type { Snippet } from "svelte";
	import Checkbox from "../controls/Checkbox.svelte";
	import Confirm from "../controls/Confirm.svelte";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";

	type Props = {
		title: string;
		onconfirm: () => Promise<void>;
		onclose: () => void;
		children: Snippet;
	};

	/** Asks before something is deleted for good, and offers to delete older backups after that. */
	const { title, onconfirm, onclose, children }: Props = $props();

	let fromBackups = $state(false);

	async function confirm() {
		await onconfirm();
		if (fromBackups) server.asksAboutOlderCopies = true;
	}
</script>

<Confirm {title} action={m.delete_for_good()} look="danger" onconfirm={confirm} {onclose}>
	{@render children()}
	<p>{m.delete_in_backups()}</p>
	<Checkbox label={m.delete_from_backups()} checked={fromBackups} onchange={(checked) => (fromBackups = checked)} />
</Confirm>
