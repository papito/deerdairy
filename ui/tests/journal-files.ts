// Runs in the page and gives the tests the module that finds and makes thumbnails, because no screen shows them yet.
import { type Attachment, server } from "../src/server.svelte.ts";

await server.refresh();
Object.assign(window, { thumbnailOf: (image: Attachment, failed?: string) => server.files.thumbnailOf(image, failed) });
