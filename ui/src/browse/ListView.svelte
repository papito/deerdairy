<script lang="ts">
	import { dayName } from "../clock.svelte.ts";
	import Button from "../controls/Button.svelte";
	import Tag from "../controls/Tag.svelte";
	import { addDays, addMonths, firstDay, fullDay, lastDay, monthOf } from "../dates.ts";
	import { Listing } from "../listing.svelte.ts";
	import { m } from "../paraglide/messages.js";
	import { type EntryList as Answer, type ListedEntry, server, type Tag as TagData } from "../server.svelte.ts";
	import type { Place, Trail } from "../trail.svelte.ts";
	import DateLimit from "./DateLimit.svelte";
	import EntryList from "./EntryList.svelte";
	import EntryTags from "./EntryTags.svelte";
	import Heading from "./Heading.svelte";
	import { thisMonth, titleOf } from "./places.ts";
	import TagDialog from "./TagDialog.svelte";

	type Props = {
		place: Extract<Place, { screen: "list" }>;
		today: string;
		trail: Trail;
		tags: Map<string, TagData>;
	};

	const { place, today, trail, tags }: Props = $props();

	const { from, to, tag: tagId } = $derived(place);
	const tag = $derived(tags.get(tagId ?? ""));
	const listing = $derived.by(() => {
		const { from, to, tag } = place;
		return trail.listing(place, () => new Listing<ListedEntry, Answer>((after) => server.listEntries({ from, to, tag }, after)));
	});
	const answer = $derived(listing.answer);
	const about = $derived(answer ? [answer.total ? m.entries_on_days({ entries: answer.total, days: answer.days! }) : m.entries_none()] : []);
	let isEditing = $state(false);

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

<Heading title={titleOf(place, tags)!} isContent={from && to ? true : !from && !to && !!tag} {about}>
	{#if tag && !server.state.damage}<Button icon="pencil" onclick={() => (isEditing = true)}>{m.tag_edit()}</Button>{/if}
	<Button icon="close" label={m.list_close()} look="quiet" onclick={() => trail.go({ screen: "day" })} />
</Heading>

<div class="narrowing">
	<DateLimit label={m.range_from()} day={from} onchange={(from) => change({ from })} />
	<DateLimit label={m.range_to()} day={to} onchange={(to) => change({ to })} />
	{#if tag}<Tag {...tag} onremove={() => change({ tag: undefined })} />{/if}
</div>
<div class="choices" role="group" aria-label={m.range_choices()}>
	{#each choices as { name, ...days } (name)}
		<Button aria-pressed={days.from === from && days.to === to} onclick={() => change(days)}>{name}</Button>
	{/each}
</div>
<p class="hint">{m.range_hint()}</p>

{#if answer?.total === 0}
	<p>{from && to && from > to ? m.range_reversed() : tag ? m.list_tag_empty() : m.list_empty()}</p>
{/if}

{#key listing}
	<EntryList {listing} opened={trail.lastEntry} bind:this={list}>
		{#snippet children(entries: ListedEntry[], before: string | undefined)}
			{#each byDay(entries) as [day, listed] (day)}
				<section aria-label={fullDay(day)} translate="no">
					{#if day !== before}
						<h2>{dayName(day)}{#if day === today}<span translate="yes">{" · "}{m.today()}</span>{/if}</h2>
					{/if}
					{#each listed as { id, firstLine, tags: ids } (id)}
						<article data-entry={id}>
							<button type="button" onclick={() => trail.go({ screen: "entry", id, date: day })}>
								{#if firstLine}<span class="line">{firstLine}</span>{:else}<EntryTags {ids} {tags} />{/if}
							</button>
							{#if firstLine}<EntryTags {ids} {tags} />{/if}
						</article>
					{/each}
				</section>
			{/each}
		{/snippet}
	</EntryList>
{/key}

{#if isEditing && tag}
	<TagDialog {tag} onclose={() => (isEditing = false)} onmerge={(into) => change({ tag: into })} ondelete={() => trail.change({ screen: "day" })} />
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

	button {
		min-height: 24px;
		padding: 0;
		border: 0;
		background: none;
		text-align: start;
		cursor: pointer;
	}

	/* The whole card can be clicked. */
	button::after {
		position: absolute;
		inset: 0;
		border-radius: var(--corner);
		content: "";
	}

	button:focus-visible {
		outline: none;
	}

	button:focus-visible::after {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}

	.line {
		display: -webkit-box;
		overflow: hidden;
		font: 600 calc(var(--writing-size) * 0.95) / 1.4 var(--writing-font);
		overflow-wrap: anywhere;
		-webkit-box-orient: vertical;
		line-clamp: 2;
		-webkit-line-clamp: 2;
	}
</style>
