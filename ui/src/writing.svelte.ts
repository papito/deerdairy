import { SvelteMap } from "svelte/reactivity";
import { findImages, type TextImage } from "./addresses.ts";
import { newId } from "./ids.ts";
import { isUnsure, ServerError } from "./errors.ts";
import { type Attachment, type Entry, type Kept, type Notice, type Save, server } from "./server.svelte.ts";
import { type Place, type Upload, Uploads } from "./uploads.svelte.ts";

const pause = 1000;
const steady = 5000;
/** Browsers finish the requests of a closed page only if they total less than 64 KiB. The remaining 4 KiB are for the other fields. */
const longestLastSave = 60 * 1024;
/** The server waits two seconds for the last save before it locks the journal. */
const lastSaveLimit = 2000;
/** How long a writer who wants to leave waits for files that are still being added, before the app asks what to do. */
const uploadLimit = 1000;
/** Until this many tries in a row have ended without a clear answer, the page only says that it is saving. */
const quietTries = 3;

const refusedNames = ["tag_name_unusable", "tag_name_too_long"];
/** Trying the same text again would not help. */
const refusedTexts = ["link_not_allowed", "image_not_allowed", "too_large", "damaged"];

type ListChange = { add: string } | { remove: string };
type TagChange = ListChange | { create: string };

/** What the session needs from the screen that shows it. */
type EntryScreen = {
	readText: () => string;
	countCharacters: () => number;
	/** Adds a tag whose name is typed but not confirmed. */
	confirmTag: () => void;
	/** The entry was changed elsewhere while this page was hidden, and nothing is unsaved here. */
	onnewer: (entry: Entry) => void;
	/** The entry is gone. This is not called if the writer has already gone somewhere else. */
	onleave: () => void;
};

type Problem =
	/** The entry was changed in another tab. If this session had text to keep, kept says where it is now. */
	| { kind: "out_of_date"; kept?: Kept }
	/** The entry was deleted in another tab. */
	| { kind: "gone" }
	| { kind: "not_saved" | "not_deleted"; error: ServerError };

/**
 * Writing is one editing session of one entry. It alone decides what has to be saved, and when, and how the session ends. The
 * screen only reports what the writer does.
 */
export class Writing {
	readonly id: string;
	date = $state("");
	/** The identifiers of the tags, with the changes that are not saved yet. */
	tags = $derived.by(() => changed(this.#savedTags, this.#tagChanges));
	/** Names of tags that the server does not know yet. */
	newTags = $derived.by(() => this.#tagChanges.flatMap((change) => ("create" in change ? change.create : [])));
	/** The name of a tag that could not be made, and why. */
	tagFailure = $state.raw<{ name: string; error: ServerError }>();
	attachments = $derived.by(() => changed(this.#savedFiles, this.#fileChanges).flatMap((id) => this.#knownFiles.get(id) ?? []));
	/** The screen has to set this once it has read the text. */
	inText = $state.raw<TextImage[]>([]);
	below = $derived.by(() => this.attachments.filter(({ id }) => !this.inText.some((image) => image.id === id)));
	uploads = new Uploads((added, place) => this.#addFile(added, place));
	/** Only the most important one. */
	problem = $derived.by((): Problem | undefined => {
		if (this.#outOfDate) return { kind: "out_of_date", ...this.#outOfDate };
		if (this.#gone === "elsewhere") return { kind: "gone" };
		if (this.#failure) return { kind: "not_saved", error: this.#failure };
		if (this.#deleteFailure) return { kind: "not_deleted", error: this.#deleteFailure };
	});
	/** For display only. "empty" means that there is nothing to keep. */
	status = $state<"empty" | "saving" | "saved">("empty");
	/** The writer wants to leave, but not everything can be saved. If isAboutFiles is set, only the files in notAdded are missing. */
	question = $state.raw<{ isAboutFiles: boolean; answer: (leave: boolean) => void }>();
	/** The uploads that have not ended, or have failed since the writer wanted to leave. */
	notAdded = $derived.by(() => this.uploads.all.filter((upload) => !this.#seenFailures.includes(upload)));

	#screen: EntryScreen;
	#session = newId();
	#number = 0;
	#answered = 0; // the highest number with an answer
	#base: number;
	#wasDeleted: boolean; // before the session
	#savedText: string;
	#savedDate: string;
	#savedTags = $state.raw<string[]>([]);
	#tagChanges = $state.raw<TagChange[]>([]);
	#savedFiles = $state.raw<string[]>([]);
	#fileChanges = $state.raw<ListChange[]>([]);
	#knownFiles = new SvelteMap<string, Attachment>();
	/** Images that were below the text during the session. Undo puts them back there. */
	#wereBelow = new Set<string>();
	#seenFailures = $state.raw<Upload[]>([]);
	#edits = 0; // counts the changes of the text
	#savedEdits = 0;
	/** An earlier save may have changed the entry, so the next one must include everything. */
	#isUnsure = false;
	#tries = 0;
	#failure = $state.raw<ServerError>(); // of the last save
	#outOfDate = $state.raw<{ kept?: Kept }>();
	#gone = $state<"here" | "elsewhere">(); // where the entry was deleted during the session
	#isDeleting = false; // the writer asked for it, but it may have failed
	#deleteFailure = $state.raw<ServerError>();
	#saving?: Promise<boolean>;
	#lastSave = -1; // the edits in a save that survives the page, while it is running
	#pauseTimer?: number;
	#steadyTimer?: number;
	#isOver = false;

	/** For a new entry, only the date is given. */
	constructor(entry: Pick<Entry, "date"> & Partial<Entry>, screen: EntryScreen) {
		this.id = entry.id ?? newId();
		this.date = this.#savedDate = entry.date;
		this.#base = entry.revision ?? 0;
		this.#savedTags = entry.tags ?? [];
		for (const file of entry.attachments ?? []) this.#knownFiles.set(file.id, file);
		this.#savedFiles = [...this.#knownFiles.keys()];
		this.#savedText = entry.text ?? "";
		this.inText = findImages(this.#savedText);
		this.#wasDeleted = !!entry.deleted;
		this.#screen = screen;
		this.#showSaved();
	}

	get isEditable() {
		return !server.state.damage && !this.#wasDeleted && !this.#outOfDate && this.#gone !== "elsewhere";
	}

	/** The entry was deleted during the session, or nothing is in it, so there is nothing to come back to. */
	get isGone() {
		return !!this.#gone || this.#isEmpty;
	}

	/** An image that disappears from the text is removed from the entry, unless undoing a change has put it back below the text. */
	changeText(images: TextImage[], isUndone: boolean) {
		this.#edits++;
		this.#deleteFailure = undefined;
		this.#plan();
		const files = changed(this.#savedFiles, this.#fileChanges);
		const [before, now] = [idsOf(this.inText), idsOf(images)];
		this.inText = images;
		for (const id of now) {
			if (before.has(id)) continue;
			if (files.includes(id)) this.#wereBelow.add(id);
			else this.#attach(id);
		}
		for (const id of before) if (!now.has(id) && !(isUndone && this.#wereBelow.has(id))) this.removeFile(id);
	}

	putBelow(id: string) {
		this.#wereBelow.add(id);
		this.#attach(id);
	}

	/** An image that was copied from another entry is unknown until it is saved. */
	fileOf(id: string): Attachment {
		return this.#knownFiles.get(id) ?? { id, name: "", type: "", size: 0, image: true };
	}

	changeDate(date: string) {
		this.date = date;
		this.#plan();
	}

	addTag(id: string) {
		if (!this.tags.includes(id)) this.#changeTags([...without(this.#tagChanges, id), { add: id }]);
	}

	/** Makes a tag, or adds the one that has this name already. */
	createTag(name: string) {
		if (!this.newTags.includes(name)) this.#changeTags([...this.#tagChanges, { create: name }]);
	}

	removeTag(id: string) {
		this.#changeTags([...without(this.#tagChanges, id), { remove: id }]);
	}

	removeNewTag(name: string) {
		this.#changeTags(this.#tagChanges.filter((change) => !("create" in change) || change.create !== name));
	}

	removeFile(id: string) {
		this.#changeFiles([...without(this.#fileChanges, id), { remove: id }]);
	}

	/** Checks whether the entry was deleted, or changed in another tab. */
	async look() {
		if (!this.#isSaved || this.isGone || !this.isEditable) return;
		try {
			const now = await server.readEntry(this.id);
			if (!this.#isSaved) return;
			if (now.deleted) this.#leaveDeleted();
			else if (now.revision !== this.#base && this.uploads.all.length === 0) this.#screen.onnewer(now);
		} catch (error) {
			if (this.#isSaved && error instanceof ServerError && error.code === "gone") this.#leaveDeleted();
		}
	}

	/** Starts a save that does not wait for an earlier one, because the page may not live for much longer. */
	hurry() {
		if (!this.#isSaved && this.#lastSave !== this.#edits) void (this.#saving ? this.#send(true) : this.#save(true));
	}

	/**
	 * Starts the last save, or returns false if closing the page now would lose text or files. Safari closes the page without asking the
	 * writer if the answer takes too long, so the length of a long text is only estimated: a new character has at most three bytes.
	 */
	mayClosePage(): boolean {
		this.#screen.confirmTag();
		const { isBusy } = this.uploads;
		if (this.#isSaved) return !isBusy;
		const added = Math.max(0, this.#screen.countCharacters() - this.#savedText.length);
		if (this.#failure || server.covered || sizeOf(this.#savedText) + 3 * added > longestLastSave) return false;
		// Safari ends the stream before pagehide, and a save would then have to wait until the server has proved itself.
		this.hurry();
		return !isBusy;
	}

	/** The journal is being locked from somewhere else, so the writer cannot be asked. Saves as much as possible before that. */
	async saveLast() {
		this.#screen.confirmTag();
		this.hurry(); // an earlier save could take all of this time
		await Promise.race([this.#finishAll(lastSaveLimit), sleep(lastSaveLimit)]);
	}

	/**
	 * Saves everything, or lets the writer decide what happens to a text that cannot be saved, or to files that are not added yet.
	 * Returns whether to leave, which is also true if everything is saved while the writer is being asked.
	 */
	async mayLeave(): Promise<boolean> {
		this.#seenFailures = this.uploads.all.filter(({ failure }) => failure);
		let leaves = await this.#finishAll(uploadLimit);
		if (!leaves) {
			this.question?.answer(false);
			const { promise, resolve } = Promise.withResolvers<boolean>();
			const question = (this.question = { isAboutFiles: this.#isSaved, answer: resolve });
			leaves = await promise;
			if (this.question === question) this.question = undefined;
		}
		if (leaves) this.uploads.removeAll();
		return leaves;
	}

	/**
	 * Like mayLeave, for a writer who goes somewhere else in the open journal. If the last save has just shown that this tab is out
	 * of date or that a tag cannot have its name, the writer must see that first.
	 */
	async mayGoOn(): Promise<boolean> {
		const hasSeenAll = this.#noteSeen();
		if (!(await this.mayLeave()) || !hasSeenAll()) return false;
		this.#markSeen();
		return true;
	}

	async remove() {
		if (!(await this.mayGoOn())) return;
		this.#deleteFailure = undefined;
		if (this.isGone) return this.leaveForGood();
		this.#isDeleting = true;
		try {
			await server.deleteEntry(this.id);
			this.leaveForGood();
		} catch (error) {
			await this.look(); // without a clear answer, the entry may have been deleted
			if (!this.#gone) this.#deleteFailure = error as ServerError;
		}
	}

	/** The entry is not here anymore, so Back in the browser must not lead to it. */
	leaveForGood() {
		if (this.#gone === "here") return;
		this.#gone = "here";
		this.stop();
		if (server.writing === this) this.#screen.onleave();
	}

	/** Returns false if the writer must see something else first, as in mayGoOn. Otherwise, the entry has to be loaded again. */
	async restorePastVersion(id: string): Promise<boolean> {
		if (this.uploads.isBusy) throw new ServerError("files_not_added");
		const hasSeenAll = this.#noteSeen();
		await this.#finishOrFail();
		if (!hasSeenAll()) return false;
		if (this.#isEmpty) await server.restoreEntry(this.id); // the writer has emptied it, so it is in Recently deleted
		await server.restorePastVersion(id);
		this.#markSeen();
		this.stop(); // what it has is not the current text anymore
		return true;
	}

	async clearPastVersions() {
		await this.#finishOrFail();
		await server.clearPastVersions(this.id);
	}

	/** The session is over, and nothing more is saved. Returns what the writer must know if something is still unsaved. */
	stop(): Notice | undefined {
		const lost = this.uploads.all.length ? "files_unsaved" : this.#isSaved ? undefined : "text_unsaved";
		this.#isOver = true;
		this.#clearTimers();
		this.uploads.removeAll();
		return lost;
	}

	/** True if the server has confirmed everything, or the session is over. */
	get #isSaved() {
		return this.#isOver || (this.#edits === this.#savedEdits && this.date === this.#savedDate && this.#tagChanges.length === 0 && this.#fileChanges.length === 0 && !this.#isUnsure);
	}

	/** Nothing is stored, or the entry is in Recently deleted because the writer has emptied it. */
	get #isEmpty() {
		return !this.#savedText.trim() && this.#savedTags.length === 0 && this.#savedFiles.length === 0;
	}

	/** Saves until nothing is left to save. Returns false if that fails or takes too long. */
	async #finish(): Promise<boolean> {
		this.#screen.confirmTag();
		const end = performance.now() + steady;
		await this.#saving; // it may be storing a date that the writer has changed back since
		while (!this.#isSaved) {
			if (!(await this.#save()) && (this.#failure || !server.isOpen || performance.now() > end)) return false;
		}
		return true;
	}

	async #finishAll(limit: number): Promise<boolean> {
		if (!(await this.#finish())) return false;
		await Promise.race([this.uploads.settle(), sleep(limit)]);
		return this.notAdded.length === 0 && (await this.#finish());
	}

	async #finishOrFail() {
		if (!(await this.#finish())) throw this.#failure ?? new ServerError("interrupted");
	}

	/** The returned function tells whether nothing new has come up since that the writer must see before leaving. */
	#noteSeen() {
		const [outOfDate, tagFailure] = [this.#outOfDate, this.tagFailure];
		return () => this.#outOfDate === outOfDate && (!this.tagFailure || this.tagFailure === tagFailure);
	}

	/** The writer knows where the text is, so the app must not mention it again. */
	#markSeen() {
		if (this.#outOfDate?.kept) void server.toldAboutKept([this.#outOfDate.kept]).catch(() => {});
	}

	#leaveDeleted() {
		if (this.#isDeleting) this.leaveForGood();
		else this.#gone = "elsewhere";
	}

	#clearTimers() {
		clearTimeout(this.#pauseTimer);
		clearTimeout(this.#steadyTimer);
		this.#steadyTimer = undefined;
	}

	#showSaved() {
		this.status = this.#isEmpty ? "empty" : "saved";
		if (this.notAdded.length === 0) this.question?.answer(true);
	}

	#changeTags(changes: TagChange[]) {
		this.#tagChanges = changes;
		this.tagFailure = undefined;
		this.#plan();
	}

	#addFile(file: Attachment, place?: Place) {
		this.#knownFiles.set(file.id, file);
		if (!file.image || !place?.take(file)) this.#attach(file.id);
	}

	#attach(id: string) {
		this.#changeFiles([...without(this.#fileChanges, id), { add: id }]);
	}

	async #learnFiles() {
		const { attachments = [] } = await server.readEntry(this.id);
		for (const file of attachments) this.#knownFiles.set(file.id, file);
	}

	#changeFiles(changes: ListChange[]) {
		this.#fileChanges = changes;
		this.#plan(0);
	}

	#plan(wait = pause) {
		if (this.#isOver) return;
		this.status = "saving";
		clearTimeout(this.#pauseTimer);
		this.#pauseTimer = window.setTimeout(() => void this.#save(), wait);
		this.#steadyTimer ??= window.setTimeout(() => void this.#save(), steady);
	}

	/** Only one save runs at a time, except for the last one of a page. */
	#save(isLast = false): Promise<boolean> {
		return (this.#saving ??= this.#send(isLast).finally(() => (this.#saving = undefined)));
	}

	#compose(): Save {
		// One new name at a time shows which one the server refuses.
		const newName = this.#tagChanges.find((change) => "create" in change);
		return {
			entry: this.id,
			session: this.#session,
			number: ++this.#number,
			base: this.#base,
			date: this.date,
			// Half of a character that needs two units cannot be stored.
			text: this.#edits !== this.#savedEdits || this.#isUnsure ? this.#screen.readText().toWellFormed() : undefined,
			addTags: addedIn(this.#tagChanges),
			removeTags: removedIn(this.#tagChanges),
			newTags: newName ? [newName.create] : [],
			addAttachments: addedIn(this.#fileChanges),
			removeAttachments: removedIn(this.#fileChanges),
		};
	}

	async #send(isLast = false): Promise<boolean> {
		this.#clearTimers();
		const edits = this.#edits;
		const changes = this.#tagChanges;
		const files = this.#fileChanges;
		const save = this.#compose();
		if (!this.#saving && !this.#isUnsure && changes.length === 0 && files.length === 0 && save.date === this.#savedDate && save.text === this.#savedText) {
			this.#savedEdits = edits;
			this.#failure = undefined;
			this.#showSaved();
			return true;
		}
		const sent = changes.filter((change) => !("create" in change) || change.create === save.newTags[0]);
		if (isLast) this.#lastSave = edits;
		try {
			const { revision, tags, attachments, outOfDate, kept } = await server.saveEntry(save, isLast && sizeOf(save.text) <= longestLastSave);
			if (save.number < this.#answered) return true; // a later save included all of this
			this.#answered = save.number;
			this.#savedEdits = edits;
			this.#savedDate = save.date;
			this.#savedText = save.text ?? this.#savedText;
			this.#tagChanges = this.#tagChanges.filter((change) => !sent.includes(change));
			this.#fileChanges = this.#fileChanges.filter((change) => !files.includes(change));
			this.#isUnsure = false;
			this.#tries = 0;
			this.#failure = undefined;
			if (outOfDate) {
				this.#outOfDate = { kept: kept ?? this.#outOfDate?.kept };
			} else {
				this.#base = revision;
				this.#savedTags = tags!;
				this.#savedFiles = attachments!;
				if (attachments!.some((id) => !this.#knownFiles.has(id))) void this.#learnFiles().catch(() => {}); // the next save tries again
			}
			if (this.#isSaved) this.#showSaved();
			else this.#plan();
			return true;
		} catch (error) {
			if (save.number < this.#answered) return true;
			return this.#fail(error as ServerError, save);
		} finally {
			if (isLast) this.#lastSave = -1;
		}
	}

	#fail(error: ServerError, save: Save): boolean {
		if (!server.isOpen) return false;
		if (refusedNames.includes(error.code)) {
			this.#tagChanges = this.#tagChanges.filter((change) => !("create" in change) || change.create !== save.newTags[0]);
			this.tagFailure = { name: save.newTags[0]!, error };
			this.#plan(0);
			return true;
		}
		this.#tries++;
		const isUnknown = isUnsure(error);
		if (isUnknown) this.#isUnsure = true;
		if (!isUnknown || this.#tries >= quietTries) this.#failure = error;
		if (!refusedTexts.includes(error.code)) this.#plan(this.#failure ? steady : pause);
		return false;
	}
}

const addedIn = (changes: TagChange[]) => changes.flatMap((change) => ("add" in change ? change.add : []));
const removedIn = (changes: TagChange[]) => changes.flatMap((change) => ("remove" in change ? change.remove : []));
const without = <Change extends TagChange>(changes: Change[], id: string) =>
	changes.filter((change) => !("add" in change && change.add === id) && !("remove" in change && change.remove === id));

function changed(saved: string[], changes: TagChange[]) {
	const [added, removed] = [addedIn(changes), removedIn(changes)];
	return [...saved.filter((id) => !added.includes(id) && !removed.includes(id)), ...added];
}

const idsOf = (images: TextImage[]) => new Set(images.map(({ id }) => id));
const sleep = (time: number) => new Promise((resolve) => setTimeout(resolve, time));
const sizeOf = (text = "") => new Blob([JSON.stringify(text)]).size;
