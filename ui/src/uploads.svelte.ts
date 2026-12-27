import { ServerError } from "./errors.ts";
import { type Attachment, server } from "./server.svelte.ts";

const largest = 500 * 1024 * 1024;
const mostTries = 3;
const refusedFiles = ["attachment_too_large", "is_folder", "file_unreadable"];

export type Place = {
	/** Puts an image there. Returns false if the text cannot be changed anymore. */
	take: (image: Attachment) => boolean;
};

export type Brought = { file: File; isFolder?: boolean; place?: Place };

/** Browsers offer a folder as a file too, although they cannot read it. */
export const filesIn = (data: DataTransfer): Brought[] =>
	[...data.items].flatMap((item): Brought[] => {
		const entry = item.webkitGetAsEntry();
		if (entry?.isDirectory) return [{ file: new File([], entry.name), isFolder: true }];
		const file = item.getAsFile();
		return file ? [{ file }] : [];
	});

export class Upload {
	readonly file: File;
	readonly place?: Place;
	/** From 0 to 1. */
	progress = $state(0);
	failure = $state.raw<ServerError>();
	#stopper = new AbortController();

	constructor({ file, isFolder, place }: Brought) {
		this.file = file;
		this.place = place;
		if (isFolder) this.failure = new ServerError("is_folder");
		else if (file.size > largest) this.failure = new ServerError("attachment_too_large");
	}

	get canRetry() {
		return !!this.failure && !refusedFiles.includes(this.failure.code);
	}

	stop() {
		this.#stopper.abort();
	}

	/** Returns nothing if the upload fails or is stopped. */
	async send(): Promise<Attachment | undefined> {
		const { signal } = this.#stopper;
		for (let tries = 1; ; tries++) {
			try {
				await this.file.slice(0, 1).arrayBuffer().catch(() => {
					throw new ServerError("file_unreadable"); // the request would only say that it was interrupted
				});
				const added = await server.addAttachment(this.file, signal, (progress) => (this.progress = progress));
				return signal.aborted ? undefined : added;
			} catch (error) {
				if (signal.aborted) return;
				if (error instanceof ServerError && error.code === "interrupted" && tries < mostTries) continue;
				this.failure = error as ServerError;
				return;
			}
		}
	}
}

/** Uploads adds files to the journal, one after the other, so that they stay in order and leave connections for everything else. */
export class Uploads {
	/** Those that are waiting, running or failed. */
	all = $state.raw<Upload[]>([]);
	isBusy = $derived(this.all.some(({ failure }) => !failure));
	/** How many files were added since the writer last started with some. */
	added = $state(0);
	#onadded: (added: Attachment, place?: Place) => void;
	#running?: Promise<void>;

	constructor(onadded: (added: Attachment, place?: Place) => void) {
		this.#onadded = onadded;
	}

	add(files: Brought[]) {
		if (!this.isBusy) this.added = 0;
		this.all = [...this.all, ...files.map((file) => new Upload(file))];
		this.#start();
	}

	retry(upload: Upload) {
		if (!this.isBusy) this.added = 0;
		upload.progress = 0;
		upload.failure = undefined;
		this.#start();
	}

	remove(upload: Upload) {
		upload.stop();
		this.all = this.all.filter((other) => other !== upload);
	}

	removeAll() {
		for (const upload of this.all) this.remove(upload);
	}

	async settle() {
		await this.#running;
	}

	#start() {
		this.#running ??= this.#run().finally(() => (this.#running = undefined));
	}

	async #run() {
		for (let next; (next = this.all.find(({ failure }) => !failure)); ) {
			const added = await next.send();
			if (!added) continue;
			this.remove(next);
			this.added++;
			this.#onadded(added, next.place);
		}
	}
}
