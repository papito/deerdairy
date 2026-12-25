<script lang="ts">
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";
	import PassphraseForm from "./PassphraseForm.svelte";
	import Screen from "./Screen.svelte";
</script>

<Screen title={m.locked_title()}>
	<PassphraseForm action={m.locked_unlock()} onsubmit={(passphrase) => server.unlock(passphrase)} />
</Screen>
