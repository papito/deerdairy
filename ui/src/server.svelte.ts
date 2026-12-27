import { flushSync } from "svelte";
import { isUnsure, ServerError } from "./errors.ts";
import { Files } from "./files.ts";
import { newId } from "./ids.ts";
import type { Page } from "./listing.svelte.ts";
import type { Writing } from "./writing.svelte.ts";

type JournalState = "none" | "locked" | "open" | "problem";
type View = "starting" | "no_session" | JournalState | "new_passphrase" | "gone";

export type State = {
	journal: JournalState;
	newPassphraseNeeded?: boolean;
	lastChange?: string;
	/** With a damaged summary, items can also be missing or out of date without being counted. */
	damage?: { items?: number; attachments?: number; structure?: boolean; summary?: boolean };
	/** What the damaged items are. The entries are listed by entry date. */
	damagedItems?: { entries?: string[]; pastVersions?: number; tags?: number; settings?: boolean; lastBackup?: boolean; unknown?: number };
	problem?: string;
	needsApp?: string;
	settings?: "damaged" | "unreadable";
	setAside?: { folder: string; names: string[] };
	backupFolder?: string;
	/** Known while the journal is open. Without it, backups stay on this computer. */
	chosenBackupFolder?: string;
};

export type Secret = { passphrase: string } | { recoveryKey: string };
type SecretName = "passphrase" | "key";

export type Font = "automatic" | "humanist" | "serif" | "old-style" | "monospace";
export type TextSize = "small" | "normal" | "large" | "very large";
/** The settings in the journal. */
export type JournalSettings = {
	lockAfterMinutes: number;
	interfaceFont: Font;
	writingFont: Font;
	interfaceTextSize: TextSize;
	writingTextSize: TextSize;
	/** "automatic", or a day such as "monday". */
	firstDayOfWeek: string;
	spellChecker: boolean;
	shortcuts: boolean;
};
/** Without a theme, the page follows the system. */
export type Theme = "" | "light" | "dark";
export type Settings = JournalSettings & { theme?: Theme; lockChoices: number[]; hasRecoveryKey: boolean };
/** Without a folder, backups stay on this computer. The problem is an error code. It is unknown while the backup after unlocking is running. */
export type Backups = { folder?: string; last?: string; overdue?: boolean; problem?: string; running?: boolean };
/** When all attachments were last read, and the damage that was found since the journal was unlocked. */
export type Check = { finished?: string; database?: boolean; attachments?: number };

/** What deleteOlderCopies would delete, and how many journals that were set aside are too damaged to tell whose copies they are. */
export type OlderCopies = { backups: number; setAside: number; unidentified?: number; asideFolder?: string };

export type Backup = { journal: string; made: string };
/** The newest first. The current journal is missing if there is none, or if it cannot be identified. */
export type BackupList = { backups: Backup[]; current?: string };

export type Attachment = {
	id: string;
	name: string;
	type: string;
	size: number;
	/** The file cannot be read. If its record is lost too, name and type are empty. */
	damaged?: boolean;
	/** The file may be shown as an image, although not every browser can show every type. Any other file can only be saved. */
	image?: boolean;
	/** The image has a thumbnail: see Files.thumbnailOf. */
	thumbnail?: boolean;
};

export type Entry = {
	id: string;
	revision: number;
	text: string;
	date: string;
	tags?: string[];
	attachments?: Attachment[];
	created: string;
	writtenOnAnotherDay?: boolean;
} & Partial<InRecentlyDeleted>;
/** Both are moments. The entry or tag stays at least until the second one. */
type InRecentlyDeleted = {
	deleted: string;
	until: string;
	/** A deleted tag that is restored together with the entry, because the entry has nothing else. */
	neededTag?: string;
};
export type DeletedEntry = ListedEntry & InRecentlyDeleted;
export type PastVersion = {
	id: string;
	tags: string[];
	attachments: Attachment[];
	/** When the text was written. */
	edited: string;
	/** The version stays at least until then. */
	until: string;
	/** The text was written in a tab that was out of date. */
	fromOutdatedTab?: boolean;
	/** As in DeletedEntry. */
	neededTag?: string;
};
/** Where a text matches a search, as positions in the string. */
export type Mark = { start: number; end: number };
type MarkedText = { text: string; marks: Mark[] };
/** Only a search returns the last four. The excerpt is there if the first line does not have every match. */
export type ListedEntry = {
	id: string;
	firstLine: string;
	date: string;
	tags?: string[];
	attachments?: Attachment[];
	firstLineMarks?: Mark[];
	excerpt?: MarkedText;
	/** The names of attachments, at most three. */
	matchingNames?: MarkedText[];
	/** How many more names match. */
	otherMatchingNames?: number;
};
/** Without a limit, a tag or a text, a list is not narrowed by it. Both days are included. An entry must have all the tags. */
export type Range = { from?: string; to?: string; tags?: string[]; text?: string };
export type EntryList = Page<ListedEntry> & { days?: number };
/** The neighbors are the nearest days with entries. */
export type DayEntries = Page<Entry> & { previousDay?: string; nextDay?: string };
export type DaySummary = { date: string; entries: number; tags: string[] };

export type Look = { name: string; color?: string; emoji?: string };
/** withNothingElse counts the entries that go to Recently deleted together with the tag. */
export type Tag = Look & { id: string; entries: number; withNothingElse: number };
export type DeletedTag = Look & {
	id: string;
	deleted: string;
	until: string;
	/** How many entries have the tag again once it is restored, and how many of them come back from Recently deleted. */
	entries: number;
	returning: number;
	/** The tag that has the same name now, and takes the place of this one if it is restored. */
	replacedBy?: string;
	/** What is deleted for good with the tag. */
	entriesGone: number;
	pastVersionsGone: number;
};
/** A deleted tag, and the one that takes its place if it is restored. */
export type TagToRestore = { tag: DeletedTag; replacement?: Tag };

/** Fields that are missing have not changed. */
export type Save = {
	entry: string;
	session: string;
	number: number;
	base: number;
	date: string;
	text?: string;
	addTags: string[];
	removeTags: string[];
	newTags: string[];
	addAttachments: string[];
	removeAttachments: string[];
};
/** Where the text of an out-of-date save is now: in a past version, or in a new entry if the original was deleted. */
export type Kept = { entry: string; pastVersion?: string };
export type Saved = { revision: number; tags?: string[]; attachments?: string[]; outOfDate?: boolean; kept?: Kept };

/** What the next screen must say about something that ended after its own screen was gone. */
export type Notice = `${SecretName}_${"changed" | "kept" | "unsure"}` | "key_useless" | "aside" | "text_unsaved" | "files_unsaved";

type Options = {
	secret?: string | null;
	body?: object;
	id?: string;
	headers?: Record<string, string>;
	/** Gets how much of the body has been sent, from 0 to 1. */
	onprogress?: (progress: number) => void;
} & Omit<RequestInit, "body" | "headers">;
type UploadRequest = { method: string; headers: Record<string, string>; body?: Blob | string; signal?: AbortSignal | null };

const contactEvery = 60_000;
const activityEvery = 30_000;
/** Pauses between the tries to reach the server, before the page gives up. Together, they take two seconds. */
const contactPauses = [100, 300, 600, 1000];

/** A server that needs longer for a save may still do it, but the page tries again. */
const saveLimit = 30_000;

const saveFailures: Record<number, string> = { 401: "locked", 404: "gone", 409: "attachment_damaged" };

/** Only these can go to a server that has not proved yet that it is Deer Dairy. They contain nothing from the writer. */
const presencePaths = ["/api/events", "/api/contact", "/api/goodbye"];

/** Server is the only part of the page that talks to the server, and it decides what the page shows. */
export class Server {
	view = $state<View>("starting");
	state = $state.raw<State>({ journal: "none" });
	/**
	 * True until the server has confirmed the current stream. Until then, another program could be answering, and an open
	 * journal must be invisible.
	 */
	covered = $state(true);
	/** Setup created or restored the journal in this tab, and its last steps are still to come. */
	isNew = $state(false);
	/** The damage that was repaired in this tab, until the writer has read about it. */
	repaired = $state.raw<State["damage"]>();
	notice = $state<Notice>();
	/** Goes up when what the page shows of the journal may be out of date. */
	changes = $state(0);
	/** Until the search index is ready, a search takes longer. */
	isSearchable = $state(false);
	/** How many seconds are left before a passphrase or recovery key can be tried again. */
	wait = $state(0);

	/** Known while the journal is open. */
	settings = $state.raw<Settings>();
	backups = $state.raw<Backups>();
	check = $state.raw<Check>();
	/** The writer has asked this tab for a check. */
	isChecking = $state(false);
	/** The page asks whether to delete older backups and copies. */
	asksAboutOlderCopies = $state(false);

	/** The writer locks the journal to restore a backup. */
	wantsBackup = false;

	files = new Files(this);

	/** What the writer is changing. It is saved before the journal is closed in this page. */
	writing?: Writing;

	#page = newId(); // for this load of the page. A duplicated tab is another page.
	#first = sessionStorage.getItem("session");
	#second = sessionStorage.getItem("journal"); // only while the journal is unlocked in this tab
	/** The server repeats this to prove that it is still the same one. It must never be sent, because another program could receive it. */
	#proof = sessionStorage.getItem("proof");
	/** The page is about to follow a link that saves a file, and stays open. */
	#isSavingFile = false;
	#left = false; // the page was closed, or the browser keeps it for the Back button
	#stream?: AbortController;
	#broken = failure();
	#contactTimer?: number;
	#confirming?: Promise<void>;
	#activityTimer?: number;
	#moreActivity = false;
	#unsure = new Set<SecretName>(); // secrets that may have been changed by a request whose outcome is unknown
	/** The new recovery key on the screen, once the writer has taken it. It may work as soon as the last step is running. */
	#newKey?: { mayWork: boolean };
	#waitTimer?: number;
	#settingsQueue: Promise<unknown> = Promise.resolve();
	#settingsChanges = 0;
	#backupsQuestions = 0;

	async start() {
		const token = location.hash.slice(1);
		history.replaceState(null, "", "/");
		// An address with a new token does not load the page again if it is opened in this tab.
		addEventListener("hashchange", () => location.reload());
		addEventListener("pagehide", () => this.#leave());
		addEventListener("pageshow", () => {
			if (this.#left) location.reload();
		});
		document.addEventListener("visibilitychange", () => {
			// This comes first, because without a stream, a save has to wait until the server has proved itself.
			if (document.visibilityState === "hidden") this.writing?.hurry();
			this.#attend();
		});
		addEventListener("beforeunload", (event) => {
			if (this.#isSavingFile) this.#isSavingFile = false;
			else if (this.writing && !this.writing.mayClosePage()) event.preventDefault();
		});
		for (const type of ["input", "keydown", "pointerdown", "scroll"]) {
			addEventListener(type, () => this.#noteActivity(), { capture: true, passive: true });
		}
		addEventListener("focus", () => this.changes++); // the writer may come from another window with the journal
		if (token) await this.#startSession(token);
		if (this.#first) {
			this.#attend();
			await this.refresh();
		} else if (this.view !== "gone") {
			this.#show("no_session");
		}
	}

	/** An unlocked journal, which can also be one that needs a new passphrase first. */
	get isOpen() {
		return this.view === "open" || this.view === "new_passphrase";
	}

	async createJournal(passphrase: string, recoveryKey?: string) {
		const create = () => this.#open("/api/journal", { passphrase, recoveryKey }, true);
		await (recoveryKey ? this.#settle("key", create, "key_useless") : create());
	}

	async unlock(secret: Secret) {
		await this.#open("/api/unlock", secret);
	}

	async setAside() {
		await this.#move("/api/set-aside");
		this.notice = "aside";
	}

	async switchTo(name: string) {
		await this.#move("/api/switch", { name });
	}

	async listBackups(folder: string): Promise<BackupList> {
		return await this.#ask("/api/backups/list", { folder });
	}

	/** Unlocks the restored journal in this tab. */
	async restoreBackup(folder: string, backup: Backup, secret: Secret, withoutUnreadable: boolean) {
		await this.#open("/api/restore", { folder, ...backup, ...secret, withoutUnreadable }, this.view === "none");
	}

	async suggestPassphrase(): Promise<string> {
		return (await this.#ask("/api/passphrase/suggestion")).passphrase;
	}

	/** Fails if the passphrase is not good enough, or the two do not match. */
	async checkNewPassphrase(passphrase: string, repeated: string) {
		await this.#send("/api/passphrase/check", { body: { passphrase } });
		if (passphrase.normalize() !== repeated.normalize()) throw new ServerError("passphrase_mismatch");
	}

	/**
	 * The current secret is needed unless the recovery key was used to unlock the journal. Without the current secret, the result
	 * can be "unclear": the journal has a new passphrase, but it may be one from a copied tab.
	 */
	async changePassphrase(newPassphrase: string, current?: Secret): Promise<"changed" | "unclear"> {
		try {
			await this.#change("passphrase", "/api/passphrase", { ...current, newPassphrase });
			return "changed";
		} catch (error) {
			if (current || !(await this.#hasNewPassphrase())) throw error;
			return "unclear";
		}
	}

	async #hasNewPassphrase(): Promise<boolean> {
		try {
			const state: State = await (await this.#send("/api/state", { method: "GET" })).json();
			return state.journal === "open" && !state.newPassphraseNeeded;
		} catch {
			return false;
		}
	}

	async suggestRecoveryKey(): Promise<string> {
		return (await this.#ask("/api/recovery-key/suggestion")).recoveryKey;
	}

	/** Returns the key as the app writes it, or fails if it has a typo. */
	async readRecoveryKey(recoveryKey: string): Promise<string> {
		return (await this.#ask("/api/recovery-key/read", { recoveryKey })).recoveryKey;
	}

	async checkRecoveryKey(recoveryKey: string) {
		await this.#send("/api/recovery-key/check", { body: { recoveryKey } });
	}

	/** The writer has copied, printed, saved or written down the new recovery key, and must be told if it will never work. */
	noteKeyTaken() {
		this.#newKey ??= { mayWork: false };
	}

	/** False if the writer has not taken the new recovery key, or if it may work. */
	get isNewKeyUseless() {
		return this.#newKey?.mayWork === false;
	}

	/** The screen with the new recovery key is gone. */
	forgetNewKey() {
		this.#newKey = undefined;
	}

	async setRecoveryKey(passphrase: string, recoveryKey: string) {
		await this.#change("key", "/api/recovery-key", { passphrase, recoveryKey }, "key_useless");
	}

	async removeRecoveryKey(passphrase: string) {
		await this.#change("key", "/api/recovery-key/remove", { passphrase });
	}

	async loadSettings() {
		const secret = this.#second;
		let settings: Settings;
		let changes: number;
		do {
			changes = this.#settingsChanges;
			settings = await (await this.#inTurn(() => this.#send("/api/settings", { method: "GET" }))).json();
		} while (changes !== this.#settingsChanges);
		if (secret === this.#second) this.settings = settings;
	}

	async changeSettings(changed: Partial<JournalSettings>) {
		await this.#changeSettings("/api/settings", changed);
	}

	async changeTheme(theme: Theme) {
		await this.#changeSettings("/api/theme", { theme });
	}

	/** Goes on until the backup after unlocking has finished, unless it is called again meanwhile. */
	async loadBackups() {
		const secret = this.#second;
		const question = ++this.#backupsQuestions;
		let backups: Backups;
		do {
			backups = await (await this.#send("/api/backups", { method: "GET" })).json();
			if (secret !== this.#second || question !== this.#backupsQuestions) return;
			this.backups = backups;
		} while (backups.running);
	}

	async loadCheck() {
		const secret = this.#second;
		const check = await (await this.#send("/api/check", { method: "GET" })).json();
		if (secret === this.#second) this.check = check;
	}

	/** Reads the whole journal. This can take minutes. */
	async checkNow() {
		const secret = this.#second;
		this.isChecking = true;
		try {
			const check = await this.#ask("/api/check");
			if (secret === this.#second) this.check = check;
		} finally {
			this.isChecking = false;
		}
	}

	/** An empty path keeps backups on this computer. */
	async useBackupFolder(folder: string) {
		await this.#send("/api/backups/folder", { body: { folder } });
		await this.backUp();
	}

	async backUp() {
		try {
			await this.#send("/api/backups/make");
		} finally {
			await Promise.allSettled([this.loadBackups(), this.loadCheck()]); // a backup can find damage
		}
	}

	async olderCopies(): Promise<OlderCopies> {
		return await (await this.#send("/api/backups/older", { method: "GET" })).json();
	}

	/** Makes a new backup first. */
	async deleteOlderCopies() {
		try {
			await this.#send("/api/backups/delete-older");
		} finally {
			await this.loadBackups().catch(() => {});
		}
	}

	/** The page changes at once, and changes back if the server refuses. */
	async #changeSettings(path: string, changed: Partial<Settings>) {
		this.#settingsChanges++;
		this.settings = { ...this.settings!, ...changed };
		try {
			await this.#inTurn(() => this.#send(path, { body: changed }));
		} catch (error) {
			await this.loadSettings().catch(() => {});
			throw error;
		}
	}

	/** Runs requests one after the other, so that the last of two quick changes to the settings wins and locking loses neither. */
	#inTurn<Result>(request: () => Promise<Result>): Promise<Result> {
		const answer = this.#settingsQueue.then(request);
		this.#settingsQueue = answer.catch(() => {});
		return answer;
	}

	async readEntry(id: string): Promise<Entry> {
		return await this.#ask("/api/entries/read", { id });
	}

	/** With a text, this waits until the search index is ready. */
	async listEntries(range: Range, after: object | undefined, signal: AbortSignal): Promise<EntryList> {
		for (;;) {
			try {
				const list = await this.#ask("/api/entries/list", { ...range, after }, { signal });
				if (range.text) this.isSearchable = true;
				return list;
			} catch (error) {
				if (!(error instanceof ServerError && error.code === "not_searchable")) throw error;
				this.isSearchable = false; // it can be built again
			}
		}
	}

	async readDay(date: string, after?: object): Promise<DayEntries> {
		return await this.#ask("/api/day", { date, after });
	}

	/** Returns only the days with entries. */
	async calendar(from: string, to: string): Promise<DaySummary[]> {
		return await this.#ask("/api/calendar", { from, to });
	}

	/** If survives is set, the browser finishes the request even if the page is closed. */
	async saveEntry(save: Save, survives: boolean): Promise<Saved> {
		const saved = await this.#ask("/api/entries/save", { ...save, offset: offset() }, { keepalive: survives, signal: AbortSignal.timeout(saveLimit) });
		this.changes++;
		return saved;
	}

	async deleteEntry(id: string) {
		await this.#changeJournal("/api/entries/delete", { id });
	}

	async listDeleted(after?: object): Promise<Page<DeletedEntry>> {
		return await this.#ask("/api/recently-deleted", { after });
	}

	async restoreEntry(id: string) {
		await this.#changeJournal("/api/entries/restore", { id });
	}

	async deleteEntryForGood(id: string) {
		await this.#changeJournal("/api/entries/delete-for-good", { id });
	}

	/** The latest first. */
	async pastVersions(entry: string): Promise<PastVersion[]> {
		return await this.#ask("/api/past-versions/list", { id: entry });
	}

	async readPastVersion(id: string): Promise<PastVersion & { text: string }> {
		return await this.#ask("/api/past-versions/read", { id });
	}

	/** What the entry has now becomes a past version. */
	async restorePastVersion(id: string) {
		await this.#changeJournal("/api/past-versions/restore", { id });
	}

	async clearPastVersions(entry: string) {
		await this.#changeJournal("/api/past-versions/clear", { id: entry });
	}

	/** An empty color or emoji removes it. */
	async changeTag(id: string, look: Partial<Look>) {
		await this.#changeJournal("/api/tags/change", { id, ...look });
	}

	/** Moves the tag to Recently deleted, after adding the other one to everything that has it. */
	async mergeTag(id: string, into: string) {
		await this.#changeJournal("/api/tags/merge", { id, into });
	}

	async deleteTag(id: string) {
		await this.#changeJournal("/api/tags/delete", { id });
	}

	async restoreTag(id: string) {
		await this.#changeJournal("/api/tags/restore", { id });
	}

	async deleteTagForGood(id: string) {
		await this.#changeJournal("/api/tags/delete-for-good", { id });
	}

	/** The deleted tags are those in Recently deleted, the latest first. */
	async tags(): Promise<{ tags: Tag[]; deleted: DeletedTag[] }> {
		return await (await this.#send("/api/tags", { method: "GET" })).json();
	}

	/** Gets the newest numbers, so that a question about the tag is right. Returns nothing if the tag is not in Recently deleted anymore. */
	async findDeletedTag(id: string): Promise<TagToRestore | undefined> {
		const { tags, deleted } = await this.tags();
		const tag = deleted.find((tag) => tag.id === id);
		return tag && { tag, replacement: tags.find(({ id }) => id === tag.replacedBy) };
	}

	/** Adds a file to the journal. After that, it can be added to an entry. */
	async addAttachment(file: File, signal: AbortSignal, onprogress: (progress: number) => void): Promise<Attachment> {
		const headers = { "X-File-Name": encodeURIComponent(file.name.toWellFormed()) };
		return await (await this.#send("/api/attachments/add", { body: file, headers, signal, onprogress })).json();
	}

	async fileAddresses(ids: string[]): Promise<string[]> {
		return await this.#ask("/api/attachments/addresses", { ids });
	}

	/** This is not a change by the writer, so it does not count in changes. */
	async storeThumbnail(original: string, thumbnail: Blob) {
		await this.#send(`/api/attachments/${original}/thumbnail`, { body: thumbnail });
	}

	/** Fails when the stream breaks. The page's other requests have probably broken too, but Firefox does not report that for images. */
	get broken(): Promise<never> {
		return this.#broken.promise;
	}

	/** Tells whether the server can send a file. */
	async canLoad(address: string): Promise<boolean> {
		return (await statusOf(address)) === 200;
	}

	/**
	 * Makes the browser save a file. The page asks first whether the server can send it, because an error would replace the page.
	 * When a page follows a link, Firefox and Safari end all its other requests, so files that are being added would have to start over.
	 */
	async saveFile(id: string) {
		const link = document.createElement("a");
		link.href = `${await this.files.addressOf(id)}/save`;
		if (this.covered) await this.#confirm();
		const status = await statusOf(link.href);
		if (status !== 200) throw new ServerError(saveFailures[status] ?? "");
		if (this.writing?.uploads.isBusy) throw new ServerError("files_not_added");
		this.#isSavingFile = true;
		link.click();
	}

	/** Texts from out-of-date tabs that the writer has not been told about yet. */
	async keptTexts(): Promise<Kept[]> {
		return await (await this.#send("/api/kept", { method: "GET" })).json();
	}

	async toldAboutKept(kept: Kept[]) {
		await this.#send("/api/kept/told", { body: { kept, offset: offset() } });
	}

	/** The answer has the path of the new folder. Aborting the signal stops the export, and the server then removes what it has written. */
	async exportJournal(folder: string, range: Range, signal: AbortSignal): Promise<{ folder: string; attachmentsMissing?: true }> {
		return this.#ask("/api/export", { folder, ...range, offset: offset() }, { keepalive: false, signal });
	}

	/**
	 * Sets a copy of the damaged journal aside, and then deletes everything that is damaged. Fails if the backups may still have a damaged
	 * attachment, but it cannot be read there, unless the writer continues without it.
	 */
	async repair(withoutUnreadable: boolean) {
		await this.#send("/api/repair", { body: { withoutUnreadable } });
		this.repaired = this.state.damage;
		this.#show("starting"); // the next screen can be the same one, but the journal can be changed there
		await this.refresh();
	}

	/** Restoring needs a locked journal. */
	async lockToRestore() {
		this.wantsBackup = true;
		await this.lock();
		this.wantsBackup = false;
	}

	/** Like quit, this never fails: when the server does not do it, the page either shows why or stays as it was. */
	async lock() {
		if (this.writing && !(await this.writing.mayLeave())) return;
		const second = this.#second;
		try {
			await this.#inTurn(() => this.#send("/api/lock"));
			if (second === this.#second) this.#closeJournal();
		} catch {}
	}

	async quit() {
		if (this.writing && !(await this.writing.mayLeave())) return;
		await this.#inTurn(() => this.#send("/api/quit")).catch(() => {});
	}

	async #startSession(token: string) {
		try {
			const { secret, proof } = await (await this.#send("/api/session", { secret: token })).json();
			this.#proof = proof;
			this.#keep(secret, null);
		} catch {
			// This tab may still have an earlier session.
		}
	}

	/** Even a failed change may have happened, or shows that something is out of date here. */
	async #changeJournal(path: string, body: object) {
		try {
			await this.#send(path, { body: { ...body, offset: offset() } });
		} finally {
			this.changes++;
		}
	}

	async #ask(path: string, body?: object, options?: { keepalive?: boolean; signal: AbortSignal }): Promise<any> {
		return await (await this.#send(path, { body, ...options })).json();
	}

	async #open(path: string, body: object, isNew = false) {
		try {
			const { secret } = await this.#ask(path, body);
			this.#keep(this.#first, secret);
			this.notice = this.repaired = undefined;
			this.isNew = isNew;
			this.#attend();
			await this.refresh();
		} catch (error) {
			// Another tab may have created the journal, or set it aside.
			if (error instanceof ServerError && ["journal_exists", "not_found"].includes(error.code)) await this.refresh();
			throw error;
		}
	}

	async #move(path: string, body?: object) {
		try {
			await this.#send(path, { body });
			this.notice = undefined;
			this.#show("starting"); // the next screen can be the same one, but belongs to another journal
		} finally {
			await this.refresh();
		}
	}

	/** The server finishes a change even if the connection breaks, so a lost answer does not mean that nothing was changed. */
	async #change(what: SecretName, path: string, body: object, refused?: Notice) {
		await this.#settle(what, async () => {
			try {
				await this.#send(path, { body, id: crypto.randomUUID() });
			} catch (error) {
				if (!isUnsure(error)) throw error;
				await this.#contact(this.#secret).catch(() => {}); // the journal may be locked by now
				throw new ServerError(`${what}_unsure`);
			}
		}, refused);
	}

	/** Follows a change of a secret to its end. If its screen is gone by then, the next one says how the change ended. */
	async #settle(what: SecretName, change: () => Promise<void>, refused: Notice = `${what}_kept`) {
		const newKey = this.#newKey;
		const mightWork = !!newKey?.mayWork;
		let notice: Notice = `${what}_changed`;
		if (newKey) newKey.mayWork = true;
		try {
			await change();
			this.#unsure.delete(what);
		} catch (error) {
			if (isUnsure(error)) this.#unsure.add(what);
			else if (newKey) newKey.mayWork = mightWork;
			notice = this.#unsure.has(what) ? `${what}_unsure` : refused;
			throw error;
		} finally {
			if (!this.isOpen && this.view !== "none") this.notice = notice;
		}
	}

	/** Asks the server which screen is right. */
	async refresh(): Promise<void> {
		const secret = this.#secret;
		if (!secret) return;
		let state: State;
		try {
			state = await (await this.#send("/api/state", { method: "GET" })).json();
		} catch (error) {
			const code = error instanceof ServerError ? error.code : undefined;
			if (code === "interrupted") return this.#left ? undefined : this.refresh(); // the server is still there, or this tab has no secret anymore
			state = { journal: "problem", problem: code };
		}
		if (secret !== this.#secret) return;
		if (this.#second && state.journal !== "open") {
			this.#keep(this.#first, null);
			this.#attend();
		}
		if (state.journal === "open" && !state.newPassphraseNeeded) {
			await this.loadSettings().catch(() => {}); // before anything is shown, so that it does not change its look
			if (secret !== this.#secret) return;
		}
		this.state = state;
		// A damaged journal cannot get a new passphrase before it is repaired.
		this.#show(state.newPassphraseNeeded && !state.damage ? "new_passphrase" : state.journal);
	}

	/** Only a visible page keeps a stream open, because browsers limit the connections to one server. */
	#attend() {
		this.covered = true;
		this.#stream?.abort();
		clearInterval(this.#contactTimer);
		if (this.#left || !this.#first) return;
		if (document.visibilityState === "visible") {
			void this.#follow();
			return;
		}
		const contact = () => void this.#contact(this.#secret).catch(() => {});
		contact();
		this.#contactTimer = window.setInterval(contact, contactEvery);
	}

	async #follow() {
		const { signal } = (this.#stream = new AbortController());
		try {
			const response = await this.#send("/api/events", { body: { page: this.#page }, signal });
			for await (const line of lines(response.body!)) {
				if (signal.aborted) return;
				const { event, proof } = JSON.parse(line);
				if (event === "accepted") {
					if (proof !== this.#proof) return this.#endSession("gone");
					this.covered = false;
					continue;
				}
				if (event === "searchable") {
					this.isSearchable = true;
					continue;
				}
				await this.#saveLast();
				if (signal.aborted) return;
				return event === "lock" ? this.#closeJournal() : this.#endSession("gone");
			}
			if (signal.aborted) return;
			this.#broken.reject(new ServerError("interrupted"));
			this.#broken = failure();
			this.covered = true;
			await this.#confirm();
		} catch (error) {
			if (!signal.aborted && !(error instanceof ServerError && error.code === "interrupted")) this.#endSession("gone");
		}
		if (!signal.aborted) this.#attend();
	}

	/** While this runs, the server still accepts changes. It locks the journal when all pages have said goodbye, or after two seconds. */
	async #saveLast() {
		await this.writing?.saveLast();
		if (this.#second) this.#sayGoodbye();
	}

	/**
	 * Makes sure that the server is still there, and still the same one. This uses the first secret, which works even while the
	 * journal is being locked, so that a last save can follow.
	 */
	#confirm(): Promise<void> {
		this.#confirming ??= this.#contact(this.#first).finally(() => (this.#confirming = undefined));
		return this.#confirming;
	}

	/**
	 * Fails if the server cannot be reached, or if another program answers. A single failed request does not prove
	 * that the server is gone: browsers end all requests when the computer changes its network, even those that never leave
	 * the computer.
	 */
	async #contact(secret: string | null) {
		for (const pause of [...contactPauses, 0]) {
			try {
				const { proof } = await (await this.#send("/api/contact", { secret, body: { page: this.#page }, keepalive: true })).json();
				if (proof === this.#proof) return;
				break;
			} catch (error) {
				const code = error instanceof ServerError ? error.code : "interrupted";
				if (this.#left || code === "unauthorized" || code === "locked") throw error;
				if (code !== "interrupted") break;
			}
			await sleep(pause);
		}
		this.#endSession("gone");
		throw new ServerError("gone");
	}

	#sayGoodbye() {
		void this.#send("/api/goodbye", { body: { page: this.#page }, keepalive: true }).catch(() => {});
	}

	#closeJournal() {
		this.state = { journal: "locked" };
		this.#show("locked");
		this.#keep(this.#first, null);
		this.#attend();
		void this.refresh(); // for the journals that were set aside
	}

	/** After "gone", another program could be answering at this address, so the page never uses it again. */
	#endSession(view: "no_session" | "gone") {
		if (this.#left) return;
		this.#show(view);
		this.#keep(null, null);
		this.#attend();
	}

	#leave() {
		if (!this.#first) return;
		this.writing?.hurry();
		this.#show("starting");
		this.#left = true;
		this.#attend();
		this.#sayGoodbye();
	}

	#noteActivity() {
		if (!this.isOpen) return;
		if (this.#activityTimer) {
			this.#moreActivity = true;
			return;
		}
		void this.#send("/api/activity").catch(() => {});
		this.#activityTimer = window.setTimeout(() => {
			this.#activityTimer = undefined;
			if (this.#moreActivity) {
				this.#moreActivity = false;
				this.#noteActivity();
			}
		}, activityEvery);
	}

	#startWaiting(seconds: number) {
		clearInterval(this.#waitTimer);
		const end = performance.now() + seconds * 1000;
		this.wait = seconds;
		this.#waitTimer = window.setInterval(() => {
			this.wait = Math.max(0, Math.ceil((end - performance.now()) / 1000));
			if (this.wait === 0) clearInterval(this.#waitTimer);
		}, 200);
	}

	get #secret() {
		return this.#second ?? this.#first;
	}

	#keep(first: string | null, second: string | null) {
		this.#first = first;
		this.#second = second;
		sessionStorage.clear();
		if (first) {
			sessionStorage.setItem("session", first);
			sessionStorage.setItem("proof", this.#proof!);
		}
		if (second) sessionStorage.setItem("journal", second);
	}

	#show(view: View) {
		if (this.#left) return;
		if (view !== "open") {
			this.notice = this.writing?.stop() ?? this.notice;
			this.settings = this.backups = this.check = undefined;
			this.asksAboutOlderCopies = this.isSearchable = false;
			this.files = new Files(this);
		}
		if (this.#newKey && view !== this.view && view !== "open") this.notice = this.isNewKeyUseless ? "key_useless" : "key_unsure";
		this.view = view;
		flushSync(); // what was visible must be gone before the page does anything else
	}

	#refuseIfGone(code = "gone") {
		if (this.view === "gone") throw new ServerError(code);
	}

	/**
	 * After a failure, updates the view and the session if needed, and then throws a ServerError. Its code is "interrupted" if the
	 * request was sent but not answered in time, even if the server is gone or the journal is locked by now. If id is given, the
	 * server notices when the browser sends the request again by itself.
	 */
	async #send(path: string, { secret = this.#secret, body, id, headers, onprogress, ...options }: Options = {}) {
		this.#refuseIfGone();
		if (body && this.covered && !presencePaths.includes(path)) await this.#confirm();
		let response: Response;
		try {
			const request = {
				method: "POST",
				headers: { Authorization: `Bearer ${secret}`, ...(body && { "Content-Type": body instanceof Blob ? body.type : "application/json" }), ...(id && { "Idempotency-Key": id }), ...headers },
				body: body instanceof Blob ? body : body && JSON.stringify(body),
				...options,
			};
			response = await (onprogress ? fetchWithProgress(path, request, onprogress) : fetch(path, request));
		} catch {
			if (!this.#left && !options.signal?.aborted && path !== "/api/contact") {
				this.covered = true;
				// The new stream confirms that the journal is still open.
				await this.#confirm().then(() => this.#attend(), () => {});
			}
			throw new ServerError("interrupted");
		}
		this.#refuseIfGone("interrupted");
		if (response.ok) return response;
		const { error, ...details } = await response.json();
		if (details.seconds) this.#startWaiting(details.seconds);
		if (response.status === 401 && path === "/api/contact" && secret === this.#second) await this.#saveLast();
		if (response.status === 401 && secret && secret === this.#second) {
			this.#keep(this.#first, null);
			this.#show("starting");
			this.#attend();
			await this.refresh();
		} else if (error === "unauthorized" && secret === this.#first) {
			this.#endSession("no_session");
		}
		throw new ServerError(error, details);
	}
}

const sleep = (time: number) => new Promise<void>((resolve) => setTimeout(resolve, time));

/** With fetch, a page cannot see how much of the body has been sent. */
function fetchWithProgress(path: string, { method, headers, body, signal }: UploadRequest, onprogress: (progress: number) => void): Promise<Response> {
	signal?.throwIfAborted();
	const { promise, resolve, reject } = Promise.withResolvers<Response>();
	const request = new XMLHttpRequest();
	request.open(method, path);
	for (const [name, value] of Object.entries(headers)) request.setRequestHeader(name, value);
	request.upload.onprogress = ({ loaded, total }) => onprogress(loaded / (total || 1));
	request.onload = () => resolve(new Response(request.responseText, { status: request.status }));
	request.onloadend = () => reject(new TypeError("the request was interrupted")); // does nothing after onload
	signal?.addEventListener("abort", () => request.abort());
	request.send(body);
	return promise;
}

/** Returns 0 if there is no answer. */
const statusOf = (address: string) => fetch(address, { method: "HEAD" }).then(({ status }) => status, () => 0);

/** How many minutes the time here is ahead of UTC. */
const offset = () => -new Date().getTimezoneOffset();

/** A promise that only fails. Browsers do not report that as an error if nothing is waiting for it. */
function failure() {
	const failure = Promise.withResolvers<never>();
	failure.promise.catch(() => {});
	return failure;
}

async function* lines(body: ReadableStream<BufferSource>) {
	const reader = body.pipeThrough(new TextDecoderStream()).getReader();
	let rest = "";
	for (;;) {
		const { done, value } = await reader.read().catch(() => ({ done: true, value: "" }));
		if (done) return;
		const parts = (rest + value).split("\n");
		rest = parts.pop()!;
		yield* parts;
	}
}

export const server = new Server();
