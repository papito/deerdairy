<script lang="ts">
	import Shortcuts from "../browse/Shortcuts.svelte";
	import Button from "../controls/Button.svelte";
	import Checkbox from "../controls/Checkbox.svelte";
	import Field from "../controls/Field.svelte";
	import Message from "../controls/Message.svelte";
	import Select from "../controls/Select.svelte";
	import { weekday, weekdays, weekStartFrom } from "../dates.ts";
	import Text from "../editor/Text.svelte";
	import { errorText } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import { type JournalSettings, server, type Tag, type Theme } from "../server.svelte.ts";
	import type { Trail } from "../trail.svelte.ts";
	import BackupsAndCheck from "./BackupsAndCheck.svelte";
	import ChangePassphrase from "./ChangePassphrase.svelte";
	import DeleteOlderButton from "./DeleteOlderButton.svelte";
	import Export from "./Export.svelte";
	import Form from "./Form.svelte";
	import NewRecoveryKey from "./NewRecoveryKey.svelte";
	import Result from "./Result.svelte";
	import Screen from "./Screen.svelte";

	type Props = {
		/** What the writer looked at last. */
		list: Trail["list"];
		tags: Map<string, Tag>;
		onback: () => void;
	};

	const { list, tags, onback }: Props = $props();

	let step = $state<"list" | "passphrase" | "new_key" | "key_made" | "check_key" | "key_checked" | "remove_key" | "key_removed" | "export">("list");
	const settings = $derived(server.settings);
	let failure = $state("");
	/** How the last change of a setting ended. */
	let outcome = $state.raw<{ name: string; failure?: string }>();
	let isShowingShortcuts = $state(false);
	let typed = $state(""); // a passphrase or recovery key
	let newKey = $state<NewRecoveryKey>()!;
	const isDamaged = !!server.state.damage;

	const themes: { value: Theme; text: string }[] = [
		{ value: "", text: m.settings_theme_system() },
		{ value: "light", text: m.settings_theme_light() },
		{ value: "dark", text: m.settings_theme_dark() },
	];
	const fonts = [
		{ value: "automatic", text: m.settings_automatic() },
		{ value: "humanist", text: m.font_humanist() },
		{ value: "serif", text: m.font_serif() },
		{ value: "old-style", text: m.font_old_style() },
		{ value: "monospace", text: m.font_monospace() },
	];
	const sizes = [
		{ value: "small", text: m.size_small() },
		{ value: "normal", text: m.size_normal() },
		{ value: "large", text: m.size_large() },
		{ value: "very large", text: m.size_very_large() },
	];
	const nameOfDay = (number: number) => weekday(`2026-12-${20 + number}`); // the 21st is a Monday
	const firstDays = [
		{ value: "automatic", text: m.settings_automatic_as({ choice: nameOfDay(weekStartFrom()) }) },
		...weekdays.map((value, i) => ({ value, text: nameOfDay(i + 1), isContent: true })),
	];

	$effect(() => {
		if (step === "list") void load();
	});

	async function load() {
		typed = failure = "";
		try {
			await server.loadSettings();
		} catch (error) {
			failure = errorText(error);
		}
	}

	async function change(name: string, send: () => Promise<void>) {
		outcome = undefined;
		try {
			await send();
			outcome = { name };
		} catch (error) {
			outcome = { name, failure: errorText(error) };
		}
	}

	async function check() {
		await server.checkRecoveryKey(typed);
		step = "key_checked";
	}

	async function replaceKey(recoveryKey: string, passphrase: string) {
		await server.setRecoveryKey(passphrase, recoveryKey);
		step = "key_made";
	}

	async function removeKey() {
		await server.removeRecoveryKey(typed);
		step = "key_removed";
	}

	const showList = () => (step = "list");

	/** Does the same as the Back button on the screen. */
	export function goBackWithin() {
		if (step === "list") return false;
		if (step === "new_key") newKey.goBack();
		else showList();
		return true;
	}

	export const isBusy = () => step !== "list";
</script>

{#snippet outcomeOf(name: string)}
	{#if outcome?.name === name && outcome.failure}
		<Message kind="warning">{outcome.failure}</Message>
	{:else}
		<div class="soft" role="status">{outcome?.name === name ? m.settings_saved() : ""}</div>
	{/if}
{/snippet}

{#snippet select(name: keyof JournalSettings, label: string, choices: { value: string | number; text: string; isContent?: boolean }[])}
	<Select {label} {choices} disabled={isDamaged} value={settings![name] as string | number} onchange={(value) => change(name, () => server.changeSettings({ [name]: value }))} />
	{@render outcomeOf(name)}
{/snippet}

{#snippet checkbox(name: "spellChecker" | "shortcuts", label: string)}
	<Checkbox {label} disabled={isDamaged} checked={settings![name]} onchange={(checked) => change(name, () => server.changeSettings({ [name]: checked }))} />
	{@render outcomeOf(name)}
{/snippet}

{#if step === "list"}
	<Screen title={m.settings()} focusTitle>
		{#if isDamaged}<Message kind="warning">{m.settings_damage()}</Message>{/if}
		{#if failure}<Message kind="warning">{failure}</Message>{/if}
		{#if settings}
			<h2>{m.settings_look()}</h2>
			<Select label={m.settings_theme()} choices={themes} value={settings.theme ?? ""} onchange={(theme) => change("theme", () => server.changeTheme(theme))} />
			{@render outcomeOf("theme")}
			{@render select("interfaceFont", m.settings_font(), fonts)}
			{@render select("interfaceTextSize", m.settings_size(), sizes)}
			{@render select("firstDayOfWeek", m.settings_first_day(), firstDays)}

			<h2>{m.settings_writing()}</h2>
			{@render select("writingFont", m.settings_writing_font(), fonts)}
			{@render select("writingTextSize", m.settings_writing_size(), sizes)}
			<div class="sample"><Text text={m.settings_sample()} /></div>
			{@render checkbox("spellChecker", m.settings_spell())}
			<p class="soft">{m.settings_spell_text()}</p>

			<h2>{m.settings_shortcuts()}</h2>
			{@render checkbox("shortcuts", m.settings_shortcuts_use())}
			<Button onclick={() => (isShowingShortcuts = true)}>{m.settings_shortcuts_show()}</Button>

			<h2>{m.settings_lock_title()}</h2>
			{@render select("lockAfterMinutes", m.settings_lock(), settings.lockChoices.map((minutes) => ({ value: minutes, text: m.settings_lock_choice({ minutes }) })))}

			{#if !isDamaged}
				<h2>{m.passphrase()}</h2>
				<Button onclick={() => (step = "passphrase")}>{m.passphrase_change()}</Button>
			{/if}
			<h2>{m.key()}</h2>
			<p>{settings.hasRecoveryKey ? m.settings_key_exists() : m.settings_key_missing()}</p>
			{#if settings.hasRecoveryKey}<Button onclick={() => (step = "check_key")}>{m.settings_key_check()}</Button>{/if}
			{#if !isDamaged}
				<Button onclick={() => (step = "new_key")}>
					{settings.hasRecoveryKey ? m.settings_key_replace() : m.settings_key_make()}
				</Button>
				{#if settings.hasRecoveryKey}
					<Button look="danger" onclick={() => (step = "remove_key")}>{m.settings_key_remove()}</Button>
				{/if}
			{/if}
			<h2>{m.export()}</h2>
			<Button onclick={() => (step = "export")}>{m.export_title()}</Button>
			<h2>{m.settings_privacy_title()}</h2>
			<p>{m.settings_privacy_text()}</p>

			<BackupsAndCheck />
		{/if}
		<div class="back"><Button look="quiet" onclick={onback}>{m.back()}</Button></div>
	</Screen>
{:else if step === "passphrase"}
	<ChangePassphrase hasRecoveryKey={!!settings?.hasRecoveryKey} onback={showList} />
{:else if step === "new_key"}
	<NewRecoveryKey
		action={settings?.hasRecoveryKey ? m.settings_key_replace() : m.settings_key_make()}
		asksPassphrase
		working={m.passphrase_changing()}
		onfinish={replaceKey}
		onback={showList}
		bind:this={newKey}
	/>
{:else if step === "key_made"}
	<Result title={m.key_made_title()} ondone={showList}>
		<p>{settings?.hasRecoveryKey ? m.key_replaced_text() : m.key_made_text()}</p>
		{#if settings?.hasRecoveryKey}<DeleteOlderButton />{/if}
	</Result>
{:else if step === "check_key"}
	<Screen title={m.key_check_title()}>
		<Form action={m.key_check()} tries onsubmit={check}>
			{#snippet fields(errorOf)}
				<Field label={m.key()} required hint={m.key_hint()} error={errorOf("secret")} bind:value={typed} />
			{/snippet}
		</Form>
		<Button look="quiet" onclick={showList}>{m.back()}</Button>
	</Screen>
{:else if step === "key_checked"}
	<Result title={m.key_checked_title()} ondone={showList}><p>{m.key_checked_text()}</p></Result>
{:else if step === "remove_key"}
	<Screen title={m.key_remove_title()} focusTitle>
		<p>{m.key_remove_text()}</p>
		<Form action={m.settings_key_remove()} look="danger" tries working={m.passphrase_changing()} onsubmit={removeKey}>
			{#snippet fields(errorOf)}
				<Field label={m.passphrase_current()} type="password" required error={errorOf("secret")} bind:value={typed} />
			{/snippet}
		</Form>
		<Button look="quiet" onclick={showList}>{m.back()}</Button>
	</Screen>
{:else if step === "export"}
	<Export {list} {tags} onback={showList} />
{:else}
	<Result title={m.key_removed_title()} ondone={showList}>
		<p>{m.key_removed_text()}</p>
		<DeleteOlderButton />
	</Result>
{/if}

{#if isShowingShortcuts}<Shortcuts onclose={() => (isShowingShortcuts = false)} />{/if}

<style>
	/* The list is long, so the way back stays in reach. */
	.back {
		position: sticky;
		bottom: 0;
		display: grid;
		padding-block: calc(var(--unit) * 2);
		background: var(--paper);
	}

	/* With space below it, the way back would move when the page gets longer at its end. */
	:global(main:has(> .card > .back)),
	:global(main > .card:has(> .back)) {
		padding-bottom: 0;
	}

	:global(.card:has(> .back)) :global(:is(button, input, select)) {
		scroll-margin-bottom: 4em;
	}

	.sample {
		padding: calc(var(--unit) * 4);
		border-radius: var(--corner);
		background: var(--page);
	}

	[role="status"]:empty {
		display: none;
	}
</style>
