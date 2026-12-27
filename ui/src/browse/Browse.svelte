<script lang="ts">
	import { tick, untrack } from "svelte";
	import { MediaQuery } from "svelte/reactivity";
	import { clock } from "../clock.svelte.ts";
	import Button from "../controls/Button.svelte";
	import { firstDay, lastDay, monthOf, toCalendar } from "../dates.ts";
	import EntryView from "../entry/EntryView.svelte";
	import KeptTexts from "../entry/KeptTexts.svelte";
	import { type PageShortcut, pressedShortcut } from "../keys.ts";
	import { m } from "../paraglide/messages.js";
	import BackupWarning from "../screens/BackupWarning.svelte";
	import Damage from "../screens/Damage.svelte";
	import FoundDamage from "../screens/FoundDamage.svelte";
	import Repaired from "../screens/Repaired.svelte";
	import Settings from "../screens/Settings.svelte";
	import { type DeletedTag, server, type Tag } from "../server.svelte.ts";
	import { byName } from "../tags.ts";
	import { Trail } from "../trail.svelte.ts";
	import DayView from "./DayView.svelte";
	import DeletedView from "./DeletedView.svelte";
	import ListView from "./ListView.svelte";
	import { titleOf } from "./places.ts";
	import SearchField from "./SearchField.svelte";
	import Shortcuts from "./Shortcuts.svelte";
	import Sidebar from "./Sidebar.svelte";

	const trail = new Trail({ screen: "day" });
	const isNarrow = new MediaQuery("width < 760px");
	const { damage, lastChange } = server.state; // later, the last change is what the writer does here

	let main = $state<HTMLElement>();
	let searchField = $state<SearchField>();
	let drawer = $state<HTMLDialogElement>();
	let tags = $state.raw<Map<string, Tag>>();
	let deletedTags = $state.raw<DeletedTag[]>();
	let month = $state(monthOf(clock.today));
	let isShowingShortcuts = $state(false);

	const place = $derived(trail.current.place);
	const known = $derived(tags ?? new Map<string, Tag>());
	const withDeleted = $derived(new Map<string, Tag | DeletedTag>([...known, ...(deletedTags ?? []).map((tag) => [tag.id, tag] as const)]));

	$effect(() => {
		if (server.covered) return;
		void server.changes;
		let isOld = false;
		server.tags().then((all) => {
			if (isOld) return;
			tags = new Map(all.tags.sort(byName).map((tag) => [tag.id, tag]));
			deletedTags = all.deleted;
		}, () => {}); // the right side explains what is wrong
		return () => (isOld = true);
	});

	/** Another tab may have changed the settings or made a backup, the drive may be connected now, and a check may have found damage. */
	function catchUp() {
		server.loadSettings().catch(() => {});
		server.loadBackups().catch(() => {});
		server.loadCheck().catch(() => {});
	}

	$effect(() => {
		if (!server.covered) catchUp();
	});

	$effect(() => {
		if (place.screen !== "list" || !tags) return;
		const left = place.tags.filter((id) => tags!.has(id));
		if (left.length < place.tags.length) trail.change({ ...place, tags: left });
	});

	/** The calendar turns to what the right side shows, unless a part of it is visible already. */
	$effect(() => {
		const { list } = trail;
		const [from, to] = list.screen === "day" ? [list.day ?? clock.today, list.day ?? clock.today] : [list.from, list.to];
		untrack(() => {
			if (to && to < firstDay(month)) month = toCalendar(monthOf(to));
			else if (from && from > lastDay(month)) month = toCalendar(monthOf(from));
		});
	});

	$effect.pre(() => {
		void trail.current.number;
		scrollTo(0, 0); // a list that the writer comes back to then scrolls to where it was
	});

	/** What had the focus may be gone now. An entry takes the focus by itself. */
	$effect(() => {
		void place;
		if (document.activeElement === document.body) focusTitle();
	});

	const focusTitle = () => main?.querySelector("h1")?.focus({ preventScroll: true });

	const openDay = (day: string) => trail.go({ screen: "day", day: day === clock.today ? undefined : day });

	function startEntry() {
		const { list } = trail;
		trail.go({ screen: "entry", date: (list.screen === "day" && list.day) || clock.today });
	}

	function showToday() {
		month = monthOf(clock.today);
		openDay(clock.today);
	}

	async function openSearch() {
		if (!searchField) trail.go(trail.list);
		await tick();
		searchField?.focus();
	}

	async function enterList() {
		await tick();
		trail.screen?.enter?.();
	}

	const shortcuts: Record<PageShortcut, () => void> = {
		N: () => void (damage || startEntry()),
		"/": openSearch,
		T: showToday,
		L: () => void server.lock(),
		"?": () => (isShowingShortcuts = true),
	};

	function press(event: KeyboardEvent) {
		if (!server.settings?.shortcuts || server.covered || trail.screen?.isBusy?.()) return;
		const pressed = pressedShortcut(event);
		if (!pressed) return;
		event.preventDefault(); // the letter must not end up in the new entry
		shortcuts[pressed]();
	}

	function openDrawer() {
		drawer!.showModal();
		drawer!.focus(); // instead of the button that locks the journal
	}

	function closeDrawer() {
		drawer!.close();
		focusTitle();
	}
</script>

<svelte:window onpopstate={({ state }) => trail.follow(state)} onfocus={catchUp} onkeydown={press} />

{#snippet search()}
	<SearchField {trail} tags={known} onenter={enterList} onleave={focusTitle} bind:this={searchField} />
{/snippet}

{#snippet sidebar(onchoose?: () => void)}
	<Sidebar {trail} today={clock.today} bind:month {tags} {lastChange} onopen={openDay} ontoday={showToday} onnew={startEntry} {onchoose} search={isNarrow.current ? undefined : search} />
{/snippet}

{#if place.screen === "settings"}
	<Settings list={trail.list} tags={known} onback={() => trail.back()} bind:this={trail.screen} />
{:else}
	<div class="browse">
		{#if isNarrow.current}
			<header>
				<Button look="quiet" icon="menu" label={m.sidebar_show()} onclick={openDrawer} />
				{@render search()}
				<Button look="quiet" icon="lock" label={m.lock()} onclick={() => server.lock()} />
			</header>
			<dialog tabindex="-1" aria-label={m.sidebar()} onclick={({ target }) => target === drawer && drawer.close()} onkeydown={undefined} bind:this={drawer}>
				<div class="side">
					{@render sidebar(closeDrawer)}
				</div>
			</dialog>
		{:else}
			<div class="skip"><Button look="primary" onclick={focusTitle}>{m.sidebar_skip()}</Button></div>
			<aside class="side" aria-label={m.sidebar()}>{@render sidebar()}</aside>
		{/if}
		<main bind:this={main}>
			<div class="column">
				{#if damage}
					<Damage {damage} />
				{:else}
					<Repaired />
					<KeptTexts onopen={(id) => trail.go({ screen: "entry", id, date: clock.today })} />
					<FoundDamage />
					<BackupWarning onsettings={() => trail.go({ screen: "settings" })} />
				{/if}
				{#key trail.current.number}
					{#if place.screen === "day"}
						<DayView
							day={place.day ?? clock.today}
							isToday={(place.day ?? clock.today) === clock.today}
							{trail}
							tags={known}
							onopen={openDay}
							onnew={startEntry}
							bind:this={trail.screen}
						/>
					{:else if place.screen === "list"}
						<ListView {place} today={clock.today} {trail} tags={known} bind:this={trail.screen} />
					{:else if place.screen === "deleted"}
						<DeletedView {trail} tags={withDeleted} {deletedTags} bind:this={trail.screen} />
					{:else}
						<EntryView id={place.id} date={place.date} back={titleOf(trail.previous, known)} tags={known} {withDeleted} onleave={() => trail.back()} />
					{/if}
				{/key}
			</div>
		</main>
	</div>
{/if}

{#if isShowingShortcuts}<Shortcuts onclose={() => (isShowingShortcuts = false)} />{/if}

<style>
	.browse {
		display: grid;
		grid-template-columns: var(--sidebar-width) minmax(0, 1fr);
		align-items: start;
	}

	.side {
		position: sticky;
		top: 0;
		display: flex;
		flex-direction: column;
		gap: calc(var(--unit) * 4);
		height: 100dvh;
		padding: calc(var(--unit) * 4);
		overflow-y: auto;
		overscroll-behavior: contain;
		scroll-padding-bottom: 7em; /* the footer covers this */
	}

	main {
		padding: var(--page-margin);
	}

	/* The width is in characters of the text. */
	.column {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: calc(var(--unit) * 5);
		max-width: var(--writing-width);
		margin-inline: auto;
		font: var(--writing-size) var(--writing-font);
	}

	:where(.column) > :global(*) {
		font: var(--text-size) / 1.45 var(--font);
	}

	/* Only the keyboard gets here. */
	.skip:not(:focus-within) {
		position: absolute;
		clip-path: inset(50%);
	}

	.skip:focus-within {
		position: fixed;
		inset-block-start: calc(var(--unit) * 2);
		inset-inline-start: calc(var(--unit) * 2);
		z-index: 3;
	}

	header {
		display: grid;
		grid-template-columns: auto minmax(0, 1fr) auto;
		align-items: center;
		gap: calc(var(--unit) * 2);
		padding: calc(var(--unit) * 2) var(--page-margin);
	}

	dialog {
		width: min(var(--sidebar-width), 86vw);
		max-width: none;
		height: 100dvh;
		max-height: none;
		margin: 0;
		padding: 0;
		border: 0;
		background: var(--page);
		box-shadow: var(--shadow-raised);
		outline: none;
		color: var(--ink);
	}

	dialog::backdrop {
		background: var(--scrim);
	}

	@media (width < 760px) {
		.browse {
			grid-template-columns: minmax(0, 1fr);
		}

		main {
			padding-top: calc(var(--unit) * 4);
		}
	}

	@media (prefers-reduced-motion: no-preference) {
		dialog[open] {
			animation: slide 0.18s ease-out;
		}

		@keyframes slide {
			from {
				translate: -100%;
			}
		}
	}
</style>
