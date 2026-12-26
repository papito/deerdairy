import { newId } from "./ids.ts";
import { ServerError } from "./errors.ts";
import { type Entry, type Kept, type Save, server } from "./server.svelte.ts";

const pause = 1000;
const steady = 5000;
/** Browsers finish the requests of a closed page only if they total less than 64 KiB. The remaining 4 KiB are for the other fields. */
const longestLastSave = 60 * 1024;
/** Until this many tries in a row have ended without a clear answer, the page only says that it is saving. */
const quietTries = 3;

const refusedNames = ["tag_name_unusable", "tag_name_too_long"];
/** Trying the same text again would not help. */
const refusedTexts = ["link_not_allowed", "image_not_allowed", "too_large", "damaged"];

type TagChange = { add: string } | { remove: string } | { create: string };

/**
 * Writing is one editing session of one entry. It alone decides what has to be saved, and when. The editor only reports
 * that something has changed.
 */
export class Writing {
	readonly id: string;
	date = $state("");
	/** The identifiers of the tags, with the changes that are not saved yet. */
	tags = $derived.by(() => this.#changedTags());
	/** Names of tags that the server does not know yet. */
	newTags = $derived.by(() => this.#tagChanges.flatMap((change) => ("create" in change ? change.create : [])));
	/** Why the last save failed. */
	failure = $state.raw<ServerError>();
	/** The name of a tag that could not be made, and why. */
	tagFailure = $state.raw<{ name: string; error: ServerError }>();
	/** Set if the entry was changed in another tab. If this session had text to keep, kept says where it is now. */
	outOfDate = $state.raw<{ kept?: Kept }>();
	/** "empty" means that there is nothing to keep. */
	status = $state<"empty" | "saving" | "saved">("empty");
	/** The writer wants to leave, but the text cannot be saved. */
	question = $state.raw<(leave: boolean) => void>();
	/** Adds a tag whose name is typed but not confirmed. The field for tags sets this. */
	confirmTag?: () => void;

	#readText: () => string;
	#countCharacters: () => number;
	#session = newId();
	#number = 0;
	#answered = 0; // the highest number with an answer
	#base: number;
	#savedText: string;
	#savedDate: string;
	#savedTags = $state.raw<string[]>([]);
	#tagChanges = $state.raw<TagChange[]>([]);
	#edits = 0; // counts the changes of the text
	#savedEdits = 0;
	/** An earlier save may have changed the entry, so the next one must include everything. */
	#isUnsure = false;
	#tries = 0;
	#saving?: Promise<boolean>;
	#lastSave = -1; // the edits in a save that survives the page, while it is running
	#pauseTimer?: number;
	#steadyTimer?: number;
	#isOver = false;

	/** For a new entry, only the date is given. */
	constructor(entry: Pick<Entry, "date"> & Partial<Entry>, readText: () => string, countCharacters: () => number) {
		this.id = entry.id ?? newId();
		this.date = this.#savedDate = entry.date;
		this.#base = entry.revision ?? 0;
		this.#savedTags = entry.tags ?? [];
		this.#savedText = entry.text ?? "";
		this.#readText = readText;
		this.#countCharacters = countCharacters;
		this.#showSaved();
	}

	/** True if the server has confirmed everything, or the session is over. */
	get isSaved() {
		return this.#isOver || (this.#edits === this.#savedEdits && this.date === this.#savedDate && this.#tagChanges.length === 0 && !this.#isUnsure);
	}

	get revision() {
		return this.#base;
	}

	changeText() {
		this.#edits++;
		this.#plan();
	}

	changeDate(date: string) {
		this.date = date;
		this.#plan();
	}

	addTag(id: string) {
		if (!this.tags.includes(id)) this.#changeTags([...this.#without(id), { add: id }]);
	}

	/** Makes a tag, or adds the one that has this name already. */
	createTag(name: string) {
		if (!this.newTags.includes(name)) this.#changeTags([...this.#tagChanges, { create: name }]);
	}

	removeTag(id: string) {
		this.#changeTags([...this.#without(id), { remove: id }]);
	}

	removeNewTag(name: string) {
		this.#changeTags(this.#tagChanges.filter((change) => !("create" in change) || change.create !== name));
	}

	/** Saves until nothing is left to save. Returns false if that fails or takes too long. */
	async finish(): Promise<boolean> {
		this.confirmTag?.();
		const end = performance.now() + steady;
		while (!this.isSaved) {
			if (!(await this.#save()) && (this.failure || !server.isOpen || performance.now() > end)) return false;
		}
		return true;
	}

	/**
	 * Saves everything, or lets the writer decide what happens to a text that cannot be saved. Returns whether to leave, which is
	 * also true if the text is saved while the writer is being asked.
	 */
	async mayLeave(): Promise<boolean> {
		if (await this.finish()) return true;
		this.question?.(false);
		const { promise, resolve } = Promise.withResolvers<boolean>();
		this.question = resolve;
		const leaves = await promise;
		if (this.question === resolve) this.question = undefined;
		return leaves;
	}

	/**
	 * Like mayLeave, for a writer who goes somewhere else in the open journal. If the last save has just shown that this tab is out
	 * of date or that a tag cannot have its name, the writer must see that first.
	 */
	async mayGoOn(): Promise<boolean> {
		const { outOfDate, tagFailure } = this;
		if (!(await this.mayLeave()) || this.outOfDate !== outOfDate || (this.tagFailure && this.tagFailure !== tagFailure)) return false;
		this.markSeen();
		return true;
	}

	/** The writer knows where the text is, so the app must not mention it again. */
	markSeen() {
		if (this.outOfDate?.kept) void server.toldAboutKept([this.outOfDate.kept]).catch(() => {});
	}

	/** Starts a save that does not wait for an earlier one, because the page may not live for much longer. */
	hurry() {
		if (!this.isSaved && this.#lastSave !== this.#edits) void (this.#saving ? this.#send(true) : this.#save(true));
	}

	/**
	 * True if closing the page now would lose text. Safari closes the page without a question if the answer takes too long, so
	 * the length of a long text is only estimated: a new character has at most three bytes.
	 */
	get needsWarning() {
		if (this.isSaved) return false;
		const added = Math.max(0, this.#countCharacters() - this.#savedText.length);
		return !!this.failure || server.covered || sizeOf(this.#savedText) + 3 * added > longestLastSave;
	}

	/** The session is over, and nothing more is saved. */
	stop() {
		this.#isOver = true;
		this.#clearTimers();
	}

	#clearTimers() {
		clearTimeout(this.#pauseTimer);
		clearTimeout(this.#steadyTimer);
		this.#steadyTimer = undefined;
	}

	#showSaved() {
		this.status = this.#savedText.trim() || this.tags.length > 0 ? "saved" : "empty";
		this.question?.(true);
	}

	#without = (id: string) => this.#tagChanges.filter((change) => !("add" in change && change.add === id) && !("remove" in change && change.remove === id));

	#changedTags() {
		const added = this.#tagChanges.flatMap((change) => ("add" in change ? change.add : []));
		const removed = this.#tagChanges.flatMap((change) => ("remove" in change ? change.remove : []));
		return [...this.#savedTags.filter((id) => !added.includes(id) && !removed.includes(id)), ...added];
	}

	#changeTags(changes: TagChange[]) {
		this.#tagChanges = changes;
		this.tagFailure = undefined;
		this.#plan();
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
			text: this.#edits !== this.#savedEdits || this.#isUnsure ? this.#readText().toWellFormed() : undefined,
			addTags: this.#tagChanges.flatMap((change) => ("add" in change ? change.add : [])),
			removeTags: this.#tagChanges.flatMap((change) => ("remove" in change ? change.remove : [])),
			newTags: newName ? [newName.create] : [],
		};
	}

	async #send(isLast = false): Promise<boolean> {
		this.#clearTimers();
		const edits = this.#edits;
		const changes = this.#tagChanges;
		const save = this.#compose();
		if (!this.#saving && !this.#isUnsure && changes.length === 0 && save.date === this.#savedDate && save.text === this.#savedText) {
			this.#savedEdits = edits;
			this.failure = undefined;
			this.#showSaved();
			return true;
		}
		const sent = changes.filter((change) => !("create" in change) || change.create === save.newTags[0]);
		if (isLast) this.#lastSave = edits;
		try {
			const { revision, tags, outOfDate, kept } = await server.saveEntry(save, isLast && sizeOf(save.text) <= longestLastSave);
			if (save.number < this.#answered) return true; // a later save included all of this
			this.#answered = save.number;
			this.#savedEdits = edits;
			this.#savedDate = save.date;
			this.#savedText = save.text ?? this.#savedText;
			this.#tagChanges = this.#tagChanges.filter((change) => !sent.includes(change));
			this.#isUnsure = false;
			this.#tries = 0;
			this.failure = undefined;
			if (outOfDate) {
				this.outOfDate = { kept: kept ?? this.outOfDate?.kept };
			} else {
				this.#base = revision;
				this.#savedTags = tags!;
			}
			if (this.isSaved) this.#showSaved();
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
		const isUnknown = ["interrupted", "internal"].includes(error.code);
		if (isUnknown) this.#isUnsure = true;
		if (!isUnknown || this.#tries >= quietTries) this.failure = error;
		if (!refusedTexts.includes(error.code)) this.#plan(this.failure ? steady : pause);
		return false;
	}
}

const sizeOf = (text = "") => new Blob([JSON.stringify(text)]).size;
