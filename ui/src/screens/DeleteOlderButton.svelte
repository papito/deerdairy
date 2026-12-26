<script lang="ts">
	import Button from "../controls/Button.svelte";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";
</script>

<Button onclick={() => (server.asksAboutOlderCopies = true)}>{m.older_delete()}</Button>
