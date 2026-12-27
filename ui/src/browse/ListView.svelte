<script lang="ts">
	import { untrack } from "svelte";
	import { dayName } from "../clock.svelte.ts";
	import Button from "../controls/Button.svelte";
	import Tag from "../controls/Tag.svelte";
	import { addDays, addMonths, firstDay, fullDay, lastDay, monthOf } from "../dates.ts";
	import { Listing } from "../listing.svelte.ts";
	import { m } from "../paraglide/messages.js";
	import { type EntryList as Answer, type ListedEntry, type Range, server, type Tag as TagData } from "../server.svelte.ts";
	import type { List, Trail } from "../trail.svelte.ts";
	import DateLimit from "./DateLimit.svelte";
	import EntryLine from "./EntryLine.svelte";
	import EntryList from "./EntryList.svelte";
	import Heading from "./Heading.svelte";
	import { hasWords, rangeOf, thisMonth, titleOf } from "./places.ts";
	import TagDialog from "./TagDialog.svelte";

	type Props = {
		place: List;
		today: string;
		trail: Trail;
		tags: Map<string, TagData>;
	};

	const { place, today, trail, tags }: Props = $props();

	/** How long the writer must have stopped typing before a screen reader says how many entries there are. */
	const quietTime = 1000;

	const { from, to } = $derived(place);
	const isSearch = $derived(hasWords(place.text));
	const chosen = $derived(place.tags.flatMap((id) => tags.get(id) ?? []));
	const onlyTag = $derived(!isSearch && chosen.length === 1 ? chosen[0] : undefined);
	const range = $derived(rangeOf(place));
	// svelte-ignore state_referenced_locally
	const listing = trail.listing("list", () => new Listing<ListedEntry, Answer, Range>((after, range, signal) => server.listEntries(range, after, signal), range));
	const answer = $derived(listing.answer);
	const count = $derived(answer && (answer.total ? m.entries_on_days({ entries: answer.total, days: answer.days! }) : m.entries_none()));
	const isPreparing = $derived(isSearch && !server.isSearchable && !listing.failure);
	let announcement = $state("");
	let isEditing = $state(false);
	/** What had the focus when the writer wanted to go to the first entry. */
	let entersFrom = $state.raw<Element | null>(null);

	$effect(() => {
		const asked = range;
		untrack(() => listing.change(asked));
	});

	$effect(() => {
		if (isPreparing) untrack(() => listing.answer && listing.restart());
	});

	$effect(() => () => listing.stop());

	$effect(() => {
		void place;
		const news = isPreparing ? m.search_preparing() : listing.isChanging ? "" : count;
		announcement = ""; // so that the same number is announced again after another search
		const timer = setTimeout(() => (announcement = news ?? ""), quietTime);
		return () => clearTimeout(timer);
	});

	$effect(() => {
		if (!entersFrom || listing.isChanging || !(answer || listing.failure)) return;
		if (document.activeElement === entersFrom) (list.firstButton() ?? document.querySelector("h1"))?.focus();
		entersFrom = null;
	});

	export const enter = () => (entersFrom = document.activeElement);

	let list = $state<EntryList<ListedEntry>>()!;
	export const remember = () => list.remember();

	const change = (more: Partial<typeof place>) => trail.change({ ...place, ...more });

	const month = $derived(monthOf(today));
	const lastMonth = $derived(addMonths(firstDay(month), -1));
	const choices = $derived([
		{ name: m.range_week(), from: addDays(today, -6), to: today },
		{ name: m.range_month(), ...thisMonth(today) },
		{ name: m.range_last_month(), from: lastMonth, to: lastDay(monthOf(lastMonth)) },
		{ name: m.range_quarter(), from: addDays(addMonths(today, -3), 1), to: today },
		{ name: m.range_all(), from: undefined, to: undefined },
	]);

	const byDay = (entries: ListedEntry[]) => [...Map.groupBy(entries, ({ date }) => date)];
</script>

<Heading title={titleOf(place, tags)!} isContent={!isSearch && (from && to ? true : !from && !to && chosen.length > 0)} about={count ? [count] : []} {announcement}>
	{#if onlyTag && !server.state.damage}<Button icon="pencil" onclick={() => (isEditing = true)}>{m.tag_edit()}</Button>{/if}
	<Button icon="close" label={m.list_close()} look="quiet" onclick={() => trail.go({ screen: "day" })} />
</Heading>

<div class="narrowing">
	<DateLimit label={m.range_from()} day={from} onchange={(from) => change({ from })} />
	<DateLimit label={m.range_to()} day={to} onchange={(to) => change({ to })} />
	{#each chosen as tag (tag.id)}
		<Tag {...tag} onremove={() => change({ tags: place.tags.filter((id) => id !== tag.id) })} />
	{/each}
</div>
<div class="choices" role="group" aria-label={m.range_choices()}>
	{#each choices as { name, ...days } (name)}
		<Button aria-pressed={days.from === from && days.to === to} onclick={() => change(days)}>{name}</Button>
	{/each}
</div>
<p class="hint">{m.range_hint()}</p>

{#if isPreparing}
	<p>{m.search_preparing()}</p>
{:else if answer?.total === 0}
	{#if from && to && from > to}
		<p>{m.range_reversed()}</p>
	{:else if !isSearch}
		<p>{chosen.length ? m.list_tags_empty({ number: chosen.length }) : m.list_empty()}</p>
	{:else if from || to || chosen.length}
		<div class="empty">
			<p>{m.search_empty_filtered()}</p>
			<Button onclick={() => change({ from: undefined, to: undefined, tags: [] })}>{m.search_unfiltered()}</Button>
		</div>
	{:else}
		<p>{m.search_empty()}</p>
	{/if}
{/if}

<EntryList {listing} opened={trail.lastEntry} bind:this={list}>
	{#snippet children(entries: ListedEntry[], before: string | undefined)}
		{#each byDay(entries) as [day, listed] (day)}
			<section aria-label={fullDay(day)} translate="no">
				{#if day !== before}
					<h2>{dayName(day)}{#if day === today}<span translate="yes">{" · "}{m.today()}</span>{/if}</h2>
				{/if}
				{#each listed as { id, date, tags: ids, ...entry } (id)}
					<article data-entry={id}>
						<EntryLine {...entry} {ids} {tags} onopen={() => trail.go({ screen: "entry", id, date })} />
					</article>
				{/each}
			</section>
		{/each}
	{/snippet}
</EntryList>

{#if isEditing && onlyTag}
	<TagDialog tag={onlyTag} onclose={() => (isEditing = false)} onmerge={(into) => change({ tags: [into] })} ondelete={() => trail.change({ screen: "day" })} />
{/if}

<style>
	.narrowing,
	.choices {
		display: flex;
		flex-wrap: wrap;
		align-items: end;
		gap: calc(var(--unit) * 2) calc(var(--unit) * 3);
	}

	.choices {
		gap: calc(var(--unit) * 1.5);
	}

	.choices > :global(button) {
		font-size: var(--small-size);
	}

	.hint {
		color: var(--ink-soft);
		font-size: var(--small-size);
	}

	@media (width < 760px) {
		.hint {
			display: none; /* the calendar is not beside the list */
		}
	}

	.empty {
		display: grid;
		justify-items: start;
		gap: calc(var(--unit) * 4);
	}

	section {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--entry-gap);
	}

	h2 {
		margin-bottom: calc(var(--unit) * -4);
		color: var(--ink-soft);
	}

	article {
		position: relative;
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: calc(var(--unit) * 1.5);
		padding: calc(var(--unit) * 3.5) calc(var(--unit) * 4);
		border: 1px solid transparent;
		border-radius: var(--corner);
		background: var(--paper);
		box-shadow: var(--shadow);
	}

	article:hover {
		box-shadow: var(--shadow-raised);
	}
</style>
