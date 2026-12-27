<script lang="ts">
	import { onDestroy } from "svelte";
	import DateLimit from "../browse/DateLimit.svelte";
	import { datesOf, rangeOf, thisMonth } from "../browse/places.ts";
	import { clock } from "../clock.svelte.ts";
	import Button from "../controls/Button.svelte";
	import Field from "../controls/Field.svelte";
	import Message from "../controls/Message.svelte";
	import TagPill from "../controls/Tag.svelte";
	import { m } from "../paraglide/messages.js";
	import { type Range, server, type Tag } from "../server.svelte.ts";
	import type { Trail } from "../trail.svelte.ts";
	import Form from "./Form.svelte";
	import Result from "./Result.svelte";
	import Screen from "./Screen.svelte";

	type Props = {
		/** What the writer looked at last. */
		list: Trail["list"];
		tags: Map<string, Tag>;
		onback: () => void;
	};

	const { list, tags, onback }: Props = $props();

	const id = $props.id();
	/** Missing if the writer looked at a day or at all entries. */
	const results = $derived.by(() => {
		const range = list.screen === "list" ? rangeOf(list) : {};
		return range.from || range.to || range.tags?.length || range.text ? range : undefined;
	});
	let dates = $state.raw<Range>(thisMonth(clock.today));
	let choice = $state<"everything" | "dates" | "results">("everything");
	const range = $derived({ everything: {}, dates, results: results ?? {} }[choice]);
	/** How many entries each choice has. */
	const totals = $state<{ dates?: number; results?: number }>({});

	let folder = $state("");
	let exported = $state.raw<Awaited<ReturnType<typeof server.exportJournal>>>();
	let running = $state.raw<AbortController>();
	let wasStopped = $state(false);

	async function exportJournal() {
		const { signal } = (running = new AbortController());
		wasStopped = false;
		try {
			exported = await server.exportJournal(folder, range, signal);
		} catch (error) {
			if (!signal.aborted) throw error;
			wasStopped = true;
		} finally {
			running = undefined;
		}
	}

	function count(name: keyof typeof totals, range: Range) {
		if (server.covered) return;
		void server.changes;
		const request = new AbortController();
		server.listEntries(range, undefined, request.signal).then(({ total }) => {
			if (!request.signal.aborted) totals[name] = total;
		}, () => {}); // the export will explain what is wrong
		return () => request.abort();
	}

	$effect(() => results && count("results", results));
	$effect(() => (choice === "dates" ? count("dates", dates) : undefined));

	onDestroy(() => running?.abort());
</script>

{#snippet option(value: typeof choice, name: string, isDescribed = false)}
	<label>
		<input type="radio" name={`${id}-choice`} {value} aria-describedby={isDescribed ? `${id}-${value}` : undefined} bind:group={choice} />
		{name}
	</label>
{/snippet}

{#snippet total(number?: number)}
	{#if number !== undefined}{number ? m.entries({ number }) : m.entries_none()}{/if}
{/snippet}

{#if exported}
	<Result title={m.export_done_title()} ondone={onback}>
		<p>{m.export_done_text()} <span translate="no">{exported.folder}</span></p>
		{#if exported.attachmentsMissing}<Message kind="warning">{m.export_attachments_missing()}</Message>{/if}
		<Message kind="warning">{m.export_warning_plain()}</Message>
	</Result>
{:else}
	<Screen title={m.export_title()} focusTitle>
		<p>{m.export_text()}</p>
		<Message kind="warning">
			<ul>
				<li>{m.export_warning_plain()}</li>
				<li>{m.export_warning_location()}</li>
				<li>{m.export_warning_synced()}</li>
			</ul>
		</Message>
		<p>{m.export_left_out()}</p>
		{#if server.state.damage}<p>{m.export_damage()}</p>{/if}
		<Form action={m.export()} working={m.export_working()} onsubmit={exportJournal}>
			{#snippet fields(errorOf)}
				<fieldset>
					<legend>{m.export_choice()}</legend>
					{@render option("everything", m.export_everything())}
					{@render option("dates", m.range())}
					{#if choice === "dates"}
						<div class="more">
							<DateLimit label={m.range_from()} day={dates.from} onchange={(from) => (dates = { ...dates, from })} />
							<DateLimit label={m.range_to()} day={dates.to} onchange={(to) => (dates = { ...dates, to })} />
							<p class="soft" role="status">
								{#if dates.from && dates.to && dates.from > dates.to}{m.range_reversed()}{:else}{@render total(totals.dates)}{/if}
							</p>
						</div>
					{/if}
					{#if results && (totals.results !== 0 || choice === "results")}
						{@render option("results", results.text ? m.export_results() : m.export_list(), true)}
						<div class="more" id={`${id}-results`}>
							{#if results.text}<p>{m.export_search({ text: results.text })}</p>{/if}
							{#if results.from || results.to}<p translate={results.from && results.to ? "no" : undefined}>{datesOf(results)}</p>{/if}
							{#each results.tags?.flatMap((id) => tags.get(id) ?? []) as tag (tag.id)}<TagPill {...tag} />{/each}
							<p class="soft">{@render total(totals.results)}</p>
						</div>
					{/if}
				</fieldset>
				<Field label={m.export_folder()} required hint={m.export_folder_hint()} error={errorOf("folder")} bind:value={folder} />
			{/snippet}
		</Form>
		{#if running}<Button onclick={() => running?.abort()}>{m.export_stop()}</Button>{/if}
		{#if wasStopped}<Message>{m.export_stopped()}</Message>{/if}
		<Button look="quiet" onclick={onback}>{m.back()}</Button>
	</Screen>
{/if}

<style>
	fieldset {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: calc(var(--unit) * 2);
	}

	fieldset > label {
		display: flex;
		align-items: center;
		gap: calc(var(--unit) * 3);
	}

	input {
		flex: none;
		width: 24px;
		height: 24px;
		margin: 0;
		accent-color: var(--accent);
	}

	.more {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: calc(var(--unit) * 2) calc(var(--unit) * 3);
		margin-inline-start: calc(24px + var(--unit) * 3);
		overflow-wrap: anywhere;
	}

	.more > p {
		flex: 1 0 100%;
	}
</style>
