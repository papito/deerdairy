import { SvelteMap, SvelteSet } from "svelte/reactivity";
import type { Attachment, Server } from "./server.svelte.ts";

const longestSide = 480; // of a thumbnail, in pixels
/** A decoded photo can take hundreds of megabytes of memory. */
const mostAtOnce = 2;

/** Files knows where the page finds the files of the journal, from one unlocking to the next locking. */
export class Files {
	/** By the identifier of the image. The ratio is width to height, and the width is missing if only a smaller thumbnail was shown. */
	shapes = new SvelteMap<string, { width?: number; ratio: number }>();
	#unusable = new SvelteSet<string>();
	#server: Server;
	#addresses = new Map<string, Promise<string>>();
	#batch?: { ids: string[]; addresses: Promise<string[]> };
	/** The results of making thumbnails, by the original. */
	#made = new Map<string, Promise<string | undefined>>();
	#lanes: Promise<unknown>[] = Array(mostAtOnce).fill(Promise.resolve());
	#nextLane = 0;

	constructor(server: Server) {
		this.#server = server;
	}

	canShow = ({ id, image, damaged }: Attachment) => !!image && !damaged && !this.#unusable.has(id);

	/** Tells whether one of the files is a card with a button to save it. */
	hasCards = (files: Attachment[]) => files.some((file) => !file.damaged && !this.canShow(file));

	noteUnusable(id: string) {
		this.#unusable.add(id);
	}

	noteShape(id: string, { naturalWidth, naturalHeight }: HTMLImageElement, isThumbnail: boolean) {
		if (isThumbnail && this.shapes.has(id)) return;
		const isReduced = isThumbnail && Math.max(naturalWidth, naturalHeight) === longestSide;
		this.shapes.set(id, { width: isReduced ? undefined : naturalWidth, ratio: naturalWidth / naturalHeight });
	}

	/** Returns the address of an image itself. When it does not load, call this again as with thumbnailOf. */
	async originalOf(id: string, failed?: string): Promise<string | undefined> {
		const address = await this.addressOf(id);
		if (!failed) return address;
		return failed === address ? `${address}?again` : undefined; // the connection may have broken
	}

	/** Calls at the same moment become one request. */
	addressOf(id: string): Promise<string> {
		let address = this.#addresses.get(id);
		if (!address) {
			const batch = (this.#batch ??= this.#startBatch());
			const index = batch.ids.push(id) - 1;
			address = batch.addresses.then((addresses) => addresses[index]!);
			this.#addresses.set(id, address);
			address.catch(() => this.#addresses.delete(id));
		}
		return address;
	}

	#startBatch() {
		const ids: string[] = [];
		const ask = () => {
			this.#batch = undefined;
			return this.#server.fileAddresses(ids);
		};
		return { ids, addresses: Promise.resolve().then(ask) };
	}

	/**
	 * Returns the address of an image's thumbnail, after making and storing it if it is missing. If it cannot be stored, this returns
	 * the address of the original, and if the browser cannot show the image, nothing. When an address does not load, call this again
	 * with that address to get the next one to try.
	 */
	async thumbnailOf(image: Attachment, failed?: string): Promise<string | undefined> {
		const original = await this.addressOf(image.id);
		if (failed === remadeAt(original)) return original;
		if (failed === original) return undefined;
		if (image.thumbnail && !failed && !this.#made.has(image.id)) return `${original}/thumbnail`;
		if (this.#server.state.damage) return original;

		let made = this.#made.get(image.id);
		if (!made) {
			made = this.#inTurn(() => Promise.race([this.#makeIfPossible(image.id, original), this.#server.broken]));
			this.#made.set(image.id, made);
			made.catch(() => this.#made.delete(image.id));
		}
		return made;
	}

	async #makeIfPossible(id: string, original: string): Promise<string | undefined> {
		try {
			return await this.#make(id, original);
		} catch {
			if (!(await this.#server.canLoad(original))) this.#made.delete(id); // the browser may still be able to show it later
			return undefined;
		}
	}

	/** Fails if the browser cannot load or decode the image. */
	async #make(id: string, original: string): Promise<string> {
		if (this.#server.files !== this) throw new Error("the journal was locked");
		const thumbnail = await scaleDown(original);
		try {
			await this.#server.storeThumbnail(id, thumbnail);
			return remadeAt(original);
		} catch {
			return original;
		}
	}

	#inTurn<Result>(work: () => Promise<Result>): Promise<Result> {
		const lane = this.#nextLane++ % mostAtOnce;
		const result = this.#lanes[lane]!.then(work);
		this.#lanes[lane] = result.catch(() => {});
		return result;
	}
}

/** At another address, the browser loads the thumbnail again. */
const remadeAt = (original: string) => `${original}/thumbnail?remade`;

async function scaleDown(address: string): Promise<Blob> {
	const image = new Image();
	image.src = address;
	await image.decode();
	const scale = Math.min(1, longestSide / Math.max(image.naturalWidth, image.naturalHeight));
	const [width, height] = [image.naturalWidth, image.naturalHeight].map((side) => Math.max(1, Math.round(side * scale))) as [number, number];
	// When drawImage makes an image much smaller, Firefox skips most of its pixels, which leaves jagged lines.
	const small = await createImageBitmap(image, { resizeWidth: width, resizeHeight: height, resizeQuality: "high" });
	const canvas = new OffscreenCanvas(width, height).getContext("2d")!;
	canvas.drawImage(small, 0, 0);
	const isOpaque = canvas.getImageData(0, 0, width, height).data.every((value, index) => index % 4 !== 3 || value === 255);
	return canvas.canvas.convertToBlob(isOpaque ? { type: "image/jpeg", quality: 0.8 } : { type: "image/png" });
}
