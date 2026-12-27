<script lang="ts">
	import { describeImages } from "../addresses.ts";
	import { countFiles } from "../attachments.ts";
	import { dayName } from "../clock.svelte.ts";
	import Button from "../controls/Button.svelte";
	import { day as dayText, fullDay } from "../dates.ts";
	import EntryContent from "../images/EntryContent.svelte";
	import { Listing } from "../listing.svelte.ts";
	import { m } from "../paraglide/messages.js";
	import { type DayEntries, type Entry, server, type Tag } from "../server.svelte.ts";
	import type { Trail } from "../trail.svelte.ts";
	import EntryList from "./EntryList.svelte";
	import EntryTags from "./EntryTags.svelte";
	import Heading from "./Heading.svelte";

	type Props = {
		day: string;
		isToday: boolean;
		trail: Trail;
		tags: Map<string, Tag>;
		onopen: (day: string) => void;
		onnew: () => void;
	};

	const { day, isToday, trail, tags, onopen, onnew }: Props = $props();

	const listing = $derived.by(() => {
		const date = day;
		return trail.listing({ screen: "day", day }, () => new Listing<Entry, DayEntries>((after) => server.readDay(date, after)));
	});
	const answer = $derived(listing.answer);
	const canWrite = !server.state.damage;

	let list = $state<EntryList<Entry>>()!;
	export const remember = () => list.remember();

	const about = $derived([
		...(isToday ? [m.today()] : []),
		...(answer ? [answer.total ? m.entries({ number: answer.total }) : m.entries_none()] : []),
	]);

	/** What a screen reader says of an entry whose text is too long for a label. */
	function nameOf({ text, attachments, tags: ids = [] }: Entry) {
		const line = describeImages(text).split("\n").map((line) => line.replace(/^[\s#>*+-]+/, "")).find(Boolean);
		return line ? line.slice(0, 80) : countFiles(attachments) || ids.map((id) => tags.get(id)?.name).join(", ");
	}
</script>

<Heading title={fullDay(day)} isContent {about}>
	{#each [["back", answer?.previousDay, m.day_previous], ["next", answer?.nextDay, m.day_next]] as const as [icon, to, label] (icon)}
		{#if to}<Button {icon} label={label({ date: dayName(to) })} onclick={() => onopen(to)} />{/if}
	{/each}
	{#if canWrite && answer?.total}<Button icon="plus" onclick={onnew}>{m.entry_new()}</Button>{/if}
</Heading>

{#if answer?.total === 0}
	<div class="empty">
		<p>{answer.previousDay || answer.nextDay || !canWrite ? m.day_empty() : m.journal_empty()}</p>
		{#if canWrite}<Button look="primary" icon="plus" onclick={onnew}>{m.entry_new()}</Button>{/if}
	</div>
{/if}

{#key listing}
	<EntryList {listing} opened={trail.lastEntry} bind:this={list}>
		{#snippet children(entries: Entry[])}
			{#each entries as entry (entry.id)}
				<article data-entry={entry.id}>
					<EntryContent text={entry.text} attachments={entry.attachments} />
					{#if entry.writtenOnAnotherDay}<p class="written">{m.entry_written({ date: dayText(entry.created.slice(0, 10)) })}</p>{/if}
					<footer>
						<EntryTags ids={entry.tags} {tags} />
						<Button look="quiet" aria-label={m.entry_open_named({ name: nameOf(entry) })} onclick={() => trail.go({ screen: "entry", id: entry.id, date: day })}>
							{m.entry_open()}
						</Button>
					</footer>
				</article>
			{/each}
		{/snippet}
	</EntryList>
{/key}

<style>
	.empty {
		display: grid;
		justify-items: start;
		gap: calc(var(--unit) * 4);
		padding-block: calc(var(--unit) * 4);
	}

	article {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: calc(var(--unit) * 3);
		padding: calc(var(--unit) * 5) calc(var(--unit) * 4) calc(var(--unit) * 3);
		border: 1px solid transparent;
		border-radius: var(--corner);
		background: var(--paper);
		box-shadow: var(--shadow);
	}

	.written {
		color: var(--ink-soft);
		font-size: var(--small-size);
	}

	footer {
		display: flex;
		align-items: center;
		gap: calc(var(--unit) * 2);
	}

	footer > :global(button) {
		flex: none;
		margin-inline-start: auto;
		font-size: var(--small-size);
	}
</style>
