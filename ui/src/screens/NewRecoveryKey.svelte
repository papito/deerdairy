<script lang="ts">
	import Button from "../controls/Button.svelte";
	import Field from "../controls/Field.svelte";
	import Message from "../controls/Message.svelte";
	import { today } from "../dates.ts";
	import { errorText, ServerError } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";
	import Form from "./Form.svelte";
	import Screen from "./Screen.svelte";

	type Props = {
		action: string;
		/** Called when the writer has typed a part of the key, with the passphrase if that was asked for. */
		onfinish: (recoveryKey: string, passphrase: string) => Promise<void>;
		asksPassphrase?: boolean;
		working?: string;
		onback: () => void;
		onskip?: () => void;
	};

	const { action, onfinish, asksPassphrase, working, onback, onskip }: Props = $props();

	let step = $state<"show" | "type">("show");
	let suggestion = $state.raw(server.suggestRecoveryKey());
	let message = $state("");
	let isTaken = false; // copied, printed, saved or written down
	let mayWork = false; // the last step is running, or has failed although the key may have been set
	let leave = $state<() => void>(); // what the writer has chosen, but must confirm first
	let typed = $state("");
	let passphrase = $state("");
	let file = "";

	const number = 1 + (crypto.getRandomValues(new Uint8Array(1))[0]! % 7);
	const made = m.key_paper_date({ date: today() });

	const { view } = server;

	$effect(() => () => {
		URL.revokeObjectURL(file);
		// While effects end, Svelte still returns the view from before.
		queueMicrotask(() => {
			if (isTaken && server.view !== view && !server.isOpen) server.notice = mayWork ? "key_unsure" : "key_useless";
		});
	});

	async function copy(recoveryKey: string) {
		message = "";
		isTaken = true;
		try {
			await navigator.clipboard.writeText(recoveryKey);
			message = m.key_copied();
		} catch {
			message = m.key_not_copied();
		}
	}

	function save(recoveryKey: string) {
		URL.revokeObjectURL(file);
		const text = [m.key_file(), recoveryKey, m.key_paper_text(), made].join("\n\n") + "\n";
		file = URL.createObjectURL(new Blob([text], { type: "text/plain;charset=utf-8" }));
		const link = document.createElement("a");
		link.href = file;
		link.download = `${m.key_file()}.txt`;
		link.click();
		message = m.key_saved();
		isTaken = true;
	}

	/** A key on paper or in a file looks valid for years, so the writer must know if it will never work. */
	const confirmed = (action: () => void) => () => {
		if (isTaken && !mayWork) leave = action;
		else action();
	};

	const showAgain = () => ((leave = undefined), (step = "show"), (message = ""));

	/** Does the same as the button on the screen that goes back. */
	export function goBack() {
		if (leave || step === "type") showAgain();
		else confirmed(onback)();
	}

	/** The server reads the whole key with the typed group in it, because it knows how a key can be typed. */
	async function checkGroup(recoveryKey: string) {
		const groups = recoveryKey.split("-");
		groups[number - 1] = typed;
		try {
			if ((await server.readRecoveryKey(groups.join("-"))) === recoveryKey) return;
		} catch (error) {
			if (!(error instanceof ServerError) || error.code !== "recovery_key_typo") throw error;
			if (error.details.unusable) throw new ServerError(error.code, error.details, "group");
		}
		throw new ServerError("wrong_group", { group: number }, "group");
	}

	async function finish(recoveryKey: string) {
		await checkGroup(recoveryKey);
		const mightWork = mayWork;
		mayWork = true;
		try {
			await onfinish(recoveryKey, passphrase);
		} catch (error) {
			mayWork = mightWork || !(error instanceof ServerError && error.path) || error.code === "internal";
			throw error;
		}
	}
</script>

{#snippet groups(recoveryKey: string)}
	<!-- Without the strong element, Firefox does not balance the lines. -->
	<strong>{#each recoveryKey.split("-") as group, i}<span>{group}{i < 6 ? "-" : ""}</span>{/each}</strong>
{/snippet}

{#if leave}
	<Screen title={m.key_leave_title()} focusTitle>
		<p>{m.key_leave_text()}</p>
		<Button look="primary" onclick={showAgain}>{m.key_show_again()}</Button>
		<Button look="danger" onclick={leave}>{m.key_leave_confirm()}</Button>
	</Screen>
{:else if step === "show"}
	<Screen title={m.key_title()} focusTitle>
		<p>{m.key_text()}</p>
		{#await suggestion then recoveryKey}
			<p class="key" translate="no">{@render groups(recoveryKey)}</p>
			<div class="actions">
				<Button onclick={() => copy(recoveryKey)}>{m.key_copy()}</Button>
				<Button onclick={() => ((isTaken = true), print())}>{m.key_print()}</Button>
				<Button onclick={() => save(recoveryKey)}>{m.key_save()}</Button>
			</div>
			<div role="status">{message}</div>
			<Button look="primary" onclick={() => ((step = "type"), (message = ""), (isTaken = true))}>{m.continue()}</Button>
			<div class="paper">
				<h2>{m.key_file()}</h2>
				<p class="paper-key" translate="no">{@render groups(recoveryKey)}</p>
				<p>{m.key_paper_text()}</p>
				<p>{made}</p>
			</div>
		{:catch error}
			<Message kind="warning">{errorText(error)}</Message>
			<Button look="primary" onclick={() => (suggestion = server.suggestRecoveryKey())}>{m.try_again()}</Button>
		{/await}
		{#if onskip}<Button look="quiet" onclick={confirmed(onskip)}>{m.key_skip()}</Button>{/if}
		<Button look="quiet" onclick={confirmed(onback)}>{m.back()}</Button>
	</Screen>
{:else}
	{#await suggestion then recoveryKey}
		<Screen title={m.key_type_title()}>
			<p>{m.key_type_text()}</p>
			<Form {action} {working} tries={asksPassphrase} onsubmit={() => finish(recoveryKey)}>
				{#snippet fields(errorOf)}
					<Field label={m.key_type_group({ number })} required error={errorOf("group")} bind:value={typed} />
					{#if asksPassphrase}
						<Field label={m.passphrase_current()} type="password" required error={errorOf("secret")} bind:value={passphrase} />
					{/if}
				{/snippet}
			</Form>
			<Button look="quiet" onclick={showAgain}>{m.key_show_again()}</Button>
		</Screen>
	{/await}
{/if}

<style>
	.key,
	.paper-key {
		text-wrap: balance;
	}

	span {
		display: inline-block;
	}

	.key {
		padding: calc(var(--unit) * 4);
		border-radius: var(--corner);
		background: var(--accent-soft);
		font: 600 var(--dialog-title-size) / 1.6 var(--monospace-font);
	}

	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: calc(var(--unit) * 2);
	}

	[role="status"]:empty {
		display: none;
	}

	.paper {
		display: none;
	}

	@media print {
		.paper {
			display: grid;
			gap: 1em;
		}

		.paper-key {
			font: 700 1.4em ui-monospace, "SF Mono", Menlo, Consolas, monospace;
		}
	}
</style>
