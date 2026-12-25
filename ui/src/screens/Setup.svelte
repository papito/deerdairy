<script lang="ts">
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";
	import PassphraseForm from "./PassphraseForm.svelte";
	import Screen from "./Screen.svelte";
</script>

<Screen title={m.setup_title()}>
	<PassphraseForm
		hint={m.setup_passphrase_hint()}
		action={m.setup_create()}
		onsubmit={(passphrase) => server.createJournal(passphrase)}
	/>
</Screen>
