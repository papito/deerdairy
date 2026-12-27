<script lang="ts">
	import { m } from "../paraglide/messages.js";

	const { folder }: { folder?: string } = $props();
</script>

{#if folder}
	<p>{m.backups_place()} <span translate="no">{folder}</span></p>
{:else}
	<p>{m.backups_local()}</p>
{/if}
