<script lang="ts">
	import { untrack } from "svelte";
	import Button from "../controls/Button.svelte";
	import Message from "../controls/Message.svelte";
	import { dateAndTime, day, localDay } from "../dates.ts";
	import EntryView from "../entry/EntryView.svelte";
	import KeptTexts from "../entry/KeptTexts.svelte";
	import { errorText } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import { type ListedEntry, server } from "../server.svelte.ts";
	import Damage from "./Damage.svelte";
	import Screen from "./Screen.svelte";
	import Settings from "./Settings.svelte";

	let inSettings = $state(false);
	let opened = $state.raw<{ id?: string }>();
	let entries = $state.raw<ListedEntry[]>([]);
	let next = $state.raw<unknown>();
	let failure = $state("");
	const { lastChange, damage, newPassphraseNeeded } = $derived(server.state);
	const isList = $derived(!server.isNew && !inSettings && !opened && !newPassphraseNeeded);

	$effect(() => {
		if (isList && !server.covered) void untrack(() => load());
	});

	async function load(after?: unknown) {
		failure = "";
		try {
			const page = await server.listEntries(after);
			entries = after ? [...entries, ...page.entries] : page.entries;
			next = page.next;
		} catch (error) {
			failure = errorText(error);
		}
	}
</script>

{#if server.isNew}
	<Screen title={m.setup_ready_title()}>
		<Message>{m.settings_privacy_text()}</Message>
		<Button look="primary" onclick={() => (server.isNew = false)}>{m.continue()}</Button>
	</Screen>
{:else if inSettings}
	<Settings onback={() => (inSettings = false)} />
{:else if opened}
	<main>
		<nav>
			<Button look="quiet" icon="lock" onclick={() => server.lock()}>{m.lock()}</Button>
			<Button look="quiet" onclick={() => server.quit()}>{m.quit()}</Button>
		</nav>
		<EntryView {...opened} date={localDay()} back={m.back()} onleave={() => (opened = undefined)} />
	</main>
{:else}
	<Screen title={m.open_title()}>
		{#if damage}<Damage {damage} />{/if}
		{#if newPassphraseNeeded}<p>{m.damage_passphrase()}</p>{/if}
		<p class="last-change">{lastChange ? m.open_last_change({ date: dateAndTime(new Date(lastChange)) }) : m.open_last_change_unknown()}</p>
		{#if isList}
			{#if !damage}
				<KeptTexts onopen={(id) => (opened = { id })} />
				<Button look="primary" icon="plus" onclick={() => (opened = {})}>{m.entry_new()}</Button>
			{/if}
			{#if failure}<Message kind="warning">{failure}</Message>{/if}
			<ul class="plain">
				{#each entries as { id, firstLine, date } (id)}
					<li>
						<Button look="quiet" onclick={() => (opened = { id })}>
							<span translate="no">{day(date)}</span>
							<span class="soft" translate="no">{firstLine || "–"}</span>
						</Button>
					</li>
				{/each}
			</ul>
			{#if next}<Button look="quiet" onclick={() => load(next)}>{m.entries_more()}</Button>{/if}
		{/if}
		<Button icon="lock" onclick={() => server.lock()}>{m.lock()}</Button>
		{#if !newPassphraseNeeded}<Button onclick={() => (inSettings = true)}>{m.settings()}</Button>{/if}
		<Button look="quiet" onclick={() => server.quit()}>{m.quit()}</Button>
	</Screen>
{/if}

<style>
	.last-change {
		text-wrap: balance;
	}

	li > :global(button) {
		justify-content: start;
		width: 100%;
		text-align: start;
	}

	li span {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	li .soft {
		flex: 1 1 0;
		font-weight: 400;
	}

	main {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		align-content: start;
		gap: calc(var(--unit) * 5);
		padding: var(--page-margin);
	}

	nav {
		display: flex;
		gap: calc(var(--unit) * 2);
	}
</style>
