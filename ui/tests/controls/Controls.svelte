<script lang="ts">
	import Button from "../../src/controls/Button.svelte";
	import Dialog from "../../src/controls/Dialog.svelte";
	import Field from "../../src/controls/Field.svelte";
	import Mark from "../../src/controls/Mark.svelte";
	import Message from "../../src/controls/Message.svelte";
	import Select from "../../src/controls/Select.svelte";
	import Tag from "../../src/controls/Tag.svelte";
	import { dateAndTime } from "../../src/dates.ts";
	import { m } from "../../src/paraglide/messages.js";
	import { colors } from "../../src/tags.ts";


	let asking = $state(false);
	let lastChange = $state("");
</script>

<main>
	<h1>{m.app_name()}</h1>

	<section>
		<Button look="primary">{m.setup_create()}</Button>
		<Button>{m.locked_unlock()}</Button>
		<Button look="quiet">{m.quit()}</Button>
		<Button look="danger">{m.quit()}</Button>
		<Button icon="lock">{m.lock()}</Button>
		<Button icon="lock" label={m.lock()} />
		<Button icon="lock" label={m.lock()} look="quiet" />
		<Button icon="bold" label={m.format_bold()} look="quiet" aria-pressed="true" />
		<Button aria-pressed="true">{m.range_month()}</Button>
	</section>

	<section>
		<Tag name="Garden" />
		{#each Object.keys(colors) as color (color)}
			<Tag name={color} {color} emoji="🦌" onremove={() => {}} />
			<Mark {color} />
		{/each}
		<Mark />
		<Mark emoji="🦌" />
	</section>

	<Field label={m.app_name()} value={m.app_name()} />
	<Field label={m.passphrase()} type="password" value="passphrase" hint={m.passphrase_new_hint()} />
	<Field label={m.passphrase()} type="password" error={m.error_wrong_passphrase()} />

	<Select
		label={m.settings_lock()}
		choices={[5, 10].map((minutes) => ({ value: minutes, text: m.settings_lock_choice({ minutes }) }))}
		value={10}
		onchange={() => {}}
	/>

	<Message>{m.gone_text()}</Message>
	<Message kind="warning">{m.settings_damaged()}</Message>
	<Message>{m.wait({ seconds: 1 })} {m.wait({ seconds: 2 })}</Message>

	<section>
		<Button onclick={() => (asking = true)}>{m.quit()}</Button>
	</section>
	{#if asking}
		<Dialog title={m.open_title()} onclose={() => (asking = false)}>
			<p>{m.gone_text()}</p>
			{#snippet actions(close)}
				<Button onclick={close}>{m.lock()}</Button>
				<Button look="danger" onclick={close}>{m.quit()}</Button>
			{/snippet}
		</Dialog>
	{/if}

	<Button look="quiet" onclick={() => (lastChange = dateAndTime(new Date("2026-12-24T18:05Z")))}>{m.open_title()}</Button>
	<time>{lastChange}</time>
</main>

<style>
	main {
		display: flex;
		flex-direction: column;
		gap: var(--entry-gap);
		max-width: 40em;
		margin: auto;
		padding: var(--page-margin);
	}

	section {
		display: flex;
		flex-wrap: wrap;
		gap: calc(var(--unit) * 3);
	}
</style>
