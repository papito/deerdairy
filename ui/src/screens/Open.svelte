<script lang="ts">
	import Button from "../controls/Button.svelte";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";
	import Screen from "./Screen.svelte";
</script>

<Screen title={m.open_title()}>
	<Button icon="lock" onclick={() => server.lock()}>{m.lock()}</Button>
	<Button look="quiet" onclick={() => server.quit()}>{m.quit()}</Button>
</Screen>
