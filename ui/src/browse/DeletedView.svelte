<script lang="ts">
	import { countFiles } from "../attachments.ts";
	import { timeLeft } from "../clock.svelte.ts";
	import Button from "../controls/Button.svelte";
	import Message from "../controls/Message.svelte";
	import Tag from "../controls/Tag.svelte";
	import { day, localDay } from "../dates.ts";
	import { Listing } from "../listing.svelte.ts";
	import { m } from "../paraglide/messages.js";
	import { type DeletedEntry, type DeletedTag, server, type Tag as TagData } from "../server.svelte.ts";
	import type { Trail } from "../trail.svelte.ts";
	import DeletedEntryButtons from "./DeletedEntryButtons.svelte";
	import DeletedTagButtons from "./DeletedTagButtons.svelte";
	import EntryLine from "./EntryLine.svelte";
	import EntryList from "./EntryList.svelte";
	import Heading from "./Heading.svelte";

	type Props = {
		trail: Trail;
		/** Also the deleted ones. */
		tags: Map<string, TagData | DeletedTag>;
		/** Missing until they are loaded. */
		deletedTags?: DeletedTag[];
	};

	const { trail, tags, deletedTags }: Props = $props();

	// svelte-ignore state_referenced_locally
	const listing = trail.listing({ screen: "deleted" }, () => new Listing<DeletedEntry>((after) => server.listDeleted(after)));
	const { answer } = $derived(listing);
	const canChange = !server.state.damage;
	const about = $derived([
		...(answer?.total ? [m.entries({ number: answer.total })] : []),
		...(deletedTags?.length ? [m.tags_number({ number: deletedTags.length })] : []),
	]);

	let root: HTMLElement;
	let list = $state<EntryList<DeletedEntry>>()!;
	export const remember = () => list.remember();

	/** What was restored last. */
	let restored = $state.raw<{ text: string; entry?: DeletedEntry }>();

	/** The tags of an entry, or the one that is restored with it. */
	const tagsOf = ({ tags = [], neededTag }: DeletedEntry) => (neededTag ? [neededTag] : tags);

	/** What an entry is called where its tags cannot be shown. */
	const nameOf = (entry: DeletedEntry) => entry.firstLine || countFiles(entry.attachments) || tagsOf(entry).map((id) => tags.get(id)?.name).join(", ") || day(entry.date);

	const open = ({ id, date }: DeletedEntry) => trail.go({ screen: "entry", id, date });

	const deletedOn = (moment: string) => m.deleted_on({ date: day(localDay(new Date(moment))) });

	/** The button that had the focus goes away with its entry or tag. */
	$effect(() => {
		void [listing.parts, deletedTags, restored];
		if (document.activeElement === document.body) root.querySelector("h1")!.focus({ preventScroll: true });
	});
</script>

<div class="view" bind:this={root}>
	<Heading title={m.deleted_title()} {about}>
		<Button icon="close" label={m.list_close()} look="quiet" onclick={() => trail.go({ screen: "day" })} />
	</Heading>
	{#if restored}
		{const { text, entry } = $derived(restored)}
		<Message>
			<p>{text}</p>
			{#if entry}<Button onclick={() => open(entry)}>{m.kept_open()}</Button>{/if}
		</Message>
	{/if}
	{#if answer?.total === 0 && deletedTags?.length === 0}
		<p>{m.deleted_empty()}</p>
	{:else}
		<p class="soft">{m.deleted_text()}</p>
	{/if}

	<section hidden={!answer?.total && !listing.failure}>
		<h2>{m.deleted_entries()}</h2>
		<EntryList {listing} opened={trail.lastEntry} bind:this={list}>
			{#snippet children(entries: DeletedEntry[])}
				{#each entries as entry (entry.id)}
					<article data-entry={entry.id}>
						<div class="what">
							<EntryLine firstLine={entry.firstLine} attachments={entry.attachments} ids={tagsOf(entry)} {tags} onopen={() => open(entry)} />
							<p class="soft"><span translate="no">{day(entry.date)}{" · "}</span>{deletedOn(entry.deleted)}<span translate="no">{" · "}</span>{timeLeft(entry.until)}</p>
						</div>
						{#if canChange}
							<DeletedEntryButtons
								{entry}
								name={nameOf(entry)}
								onrestored={() => (restored = { text: m.restored_entry({ date: day(entry.date) }), entry })}
								ongone={() => (restored = undefined)}
							/>
						{/if}
					</article>
				{/each}
			{/snippet}
		</EntryList>
	</section>

	{#if deletedTags?.length}
		<section>
			<h2>{m.tags()}</h2>
			<ul class="plain">
				{#each deletedTags as tag (tag.id)}
					<li>
						<div class="what">
							<div><Tag {...tag} /></div>
							<p class="soft">
								{m.deleted_tag_entries({ number: tag.entries })}<span translate="no">{" · "}</span>{deletedOn(tag.deleted)}<span translate="no">{" · "}</span>{timeLeft(tag.until)}
							</p>
						</div>
						{#if canChange}<DeletedTagButtons {tag} onrestored={(name) => (restored = { text: m.restored_tag({ name }) })} />{/if}
					</li>
				{/each}
			</ul>
		</section>
	{/if}
</div>

<style>
	.view,
	section {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: calc(var(--unit) * 5);
	}

	section[hidden] {
		display: none;
	}

	section {
		gap: calc(var(--unit) * 3);
	}

	h2,
	.soft {
		color: var(--ink-soft);
	}

	ul {
		display: grid;
		gap: var(--entry-gap);
	}

	article,
	li {
		position: relative;
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: calc(var(--unit) * 3) calc(var(--unit) * 4);
		padding: calc(var(--unit) * 3.5) calc(var(--unit) * 4);
		border: 1px solid transparent;
		border-radius: var(--corner);
		background: var(--paper);
		box-shadow: var(--shadow);
	}

	.what {
		display: grid;
		flex: 1 1 18em;
		grid-template-columns: minmax(0, 1fr);
		gap: calc(var(--unit) * 1.5);
		min-width: 0;
	}

	.what p {
		font-size: var(--small-size);
	}
</style>
