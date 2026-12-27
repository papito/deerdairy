<script lang="ts">
	import Button from "../controls/Button.svelte";
	import Confirm from "../controls/Confirm.svelte";
	import Message from "../controls/Message.svelte";
	import { firstDay, monthAndYear, monthOf } from "../dates.ts";
	import { m } from "../paraglide/messages.js";
	import { server, type State } from "../server.svelte.ts";

	const { damage }: { damage: NonNullable<State["damage"]> } = $props();

	const items = $derived(server.state.damagedItems ?? {});
	const months = $derived([...Map.groupBy(items.entries ?? [], monthOf)]);
	const losesItems = $derived(damage.items || damage.attachments);
	let isAsking = $state(false);
</script>

<Message kind="warning">
	<details open>
		<summary><strong>{m.damage_title()}</strong></summary>
		<ul>
			{#each months as [month, { length }] (month)}<li>{m.damage_entries({ number: length, month: monthAndYear(firstDay(month)) })}</li>{/each}
			{#if items.pastVersions}<li>{m.damage_past_versions({ number: items.pastVersions })}</li>{/if}
			{#if items.tags}<li>{m.damage_tags({ number: items.tags })}</li>{/if}
			{#if items.settings}<li>{m.damage_settings()}</li>{/if}
			{#if damage.attachments}<li>{m.damage_attachments({ number: damage.attachments })}</li>{/if}
			{#if items.unknown}<li>{m.damage_unknown({ number: items.unknown })}</li>{/if}
			{#if damage.structure || items.lastBackup}<li>{m.damage_structure()}</li>{/if}
			{#if damage.summary}<li>{m.damage_summary()}</li>{/if}
		</ul>
		<p>{m.damage_read_only()}</p>
	</details>
	<div>
		<Button onclick={() => server.lockToRestore()}>{m.restore_backup()}</Button>
		<Button onclick={() => (isAsking = true)}>{losesItems ? m.damage_drop() : m.damage_repair()}</Button>
	</div>
</Message>

{#if isAsking}
	<Confirm
		title={losesItems ? m.damage_drop_title() : m.damage_repair_title()}
		action={losesItems ? m.damage_drop() : m.damage_repair()}
		onconfirm={(withoutUnreadable) => server.repair(withoutUnreadable)}
		onclose={() => (isAsking = false)}
	>
		{#if losesItems}<p>{m.damage_drop_text()}</p>{/if}
		{#if damage.attachments}<p>{m.damage_drop_attachments()}</p>{/if}
		<p>{m.damage_copy()}</p>
	</Confirm>
{/if}

<style>
	summary {
		min-height: 24px;
		cursor: pointer;
	}

	ul {
		margin-block: var(--unit) calc(var(--unit) * 2);
	}

	div {
		display: flex;
		flex-wrap: wrap;
		gap: calc(var(--unit) * 2);
		margin-top: calc(var(--unit) * 2);
	}
</style>
