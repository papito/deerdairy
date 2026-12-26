import { svelte } from "@sveltejs/vite-plugin-svelte";
import { defineConfig } from "vite";

export default defineConfig({
	plugins: [svelte({ configFile: false })],
	build: {
		target: ["chrome125", "firefox128", "safari17.5"],
		assetsInlineLimit: 0, // the security policy forbids data: addresses
		modulePreload: { polyfill: false },
		reportCompressedSize: false,
		chunkSizeWarningLimit: 1000,
	},
});
