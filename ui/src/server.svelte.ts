import { flushSync } from "svelte";
import { ServerError } from "./errors.ts";

type JournalState = "none" | "locked" | "open" | "problem";
type View = "starting" | "no_session" | JournalState | "new_passphrase" | "gone";

export type State = {
	journal: JournalState;
	newPassphraseNeeded?: boolean;
	lastChange?: string;
	damage?: { items?: number; attachments?: number; structure?: boolean };
	problem?: string;
	needsApp?: string;
	settings?: "damaged" | "unreadable";
	setAside?: { folder: string; names: string[] };
};

export type Secret = { passphrase: string } | { recoveryKey: string };
export type Settings = { lockAfterMinutes: number; lockChoices: number[]; hasRecoveryKey: boolean };

/** What the next screen must say about something that ended after its own screen was gone. */
export type Notice = `${"passphrase" | "key"}_${"changed" | "kept" | "unsure"}` | "aside";

const contactEvery = 60_000;
const activityEvery = 30_000;
/** Pauses between the tries to reach the server, before the page gives up. Together, they take two seconds. */
const contactPauses = [100, 300, 600, 1000];

/** Only these can go to a server that has not proved yet that it is Deer Dairy. They contain nothing from the writer. */
const presencePaths = ["/api/events", "/api/contact", "/api/goodbye"];

/** Server is the only part of the page that talks to the server, and it decides what the page shows. */
class Server {
	view = $state<View>("starting");
	state = $state.raw<State>({ journal: "none" });
	/**
	 * True until the server has confirmed the current stream. Until then, another program could be answering, and an open
	 * journal must be invisible.
	 */
	covered = $state(true);
	/** The journal was created in this tab a moment ago. */
	isNew = $state(false);
	notice = $state<Notice>();
	/** How many seconds are left before a passphrase or recovery key can be tried again. */
	wait = $state(0);

	#page = crypto.randomUUID().replaceAll("-", ""); // for this load of the page. A duplicated tab is another page.
	#first = sessionStorage.getItem("session");
	#second = sessionStorage.getItem("journal"); // only while the journal is unlocked in this tab
	/** The server repeats this to prove that it is still the same one. It must never be sent, because another program could receive it. */
	#proof = sessionStorage.getItem("proof");
	#left = false; // the page was closed, or the browser keeps it for the Back button
	#stream?: AbortController;
	#contactTimer?: number;
	#contacting?: Promise<void>;
	#activityTimer?: number;
	#moreActivity = false;
	#unsure = new Set<string>(); // secrets that may have been changed by a request whose outcome is unknown
	#waitTimer?: number;

	async start() {
		const token = location.hash.slice(1);
		history.replaceState(null, "", "/");
		// An address with a new token does not load the page again if it is opened in this tab.
		addEventListener("hashchange", () => location.reload());
		addEventListener("pagehide", () => this.#leave());
		addEventListener("pageshow", () => {
			if (this.#left) location.reload();
		});
		document.addEventListener("visibilitychange", () => this.#attend());
		for (const type of ["input", "keydown", "pointerdown", "scroll"]) {
			addEventListener(type, () => this.#noteActivity(), { capture: true, passive: true });
		}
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
		await this.#open("/api/journal", { passphrase, recoveryKey }, true);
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

	async suggestPassphrase(): Promise<string> {
		return (await this.#ask("/api/passphrase/suggestion")).passphrase;
	}

	/** Fails if the passphrase is not good enough, or the two do not match. */
	async checkNewPassphrase(passphrase: string, repeated: string) {
		await this.#send("/api/passphrase/check", { body: { passphrase } });
		if (passphrase.normalize() !== repeated.normalize()) throw new ServerError("passphrase_mismatch");
	}

	/** The current secret is needed unless the recovery key was used to unlock the journal. */
	async changePassphrase(newPassphrase: string, current?: Secret) {
		await this.#change("passphrase", "/api/passphrase", { ...current, newPassphrase });
	}

	/** Tells whether the open journal has got the new passphrase that it needed, from this page or from a copied tab. */
	async hasNewPassphrase(): Promise<boolean> {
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

	async setRecoveryKey(passphrase: string, recoveryKey: string) {
		await this.#change("key", "/api/recovery-key", { passphrase, recoveryKey });
	}

	async removeRecoveryKey(passphrase: string) {
		await this.#change("key", "/api/recovery-key/remove", { passphrase });
	}

	async settings(): Promise<Settings> {
		return await (await this.#send("/api/settings", { method: "GET" })).json();
	}

	async changeSettings(changed: Pick<Settings, "lockAfterMinutes">) {
		await this.#send("/api/settings", { body: changed });
	}

	/** Like quit, this never fails: when the server does not do it, the page either shows why or stays as it was. */
	async lock() {
		const second = this.#second;
		try {
			await this.#send("/api/lock");
			if (second === this.#second) this.#closeJournal();
		} catch {}
	}

	async quit() {
		await this.#send("/api/quit").catch(() => {});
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

	async #ask(path: string, body?: object): Promise<any> {
		return await (await this.#send(path, { body })).json();
	}

	async #open(path: string, body: object, isNew = false) {
		try {
			const { secret } = await this.#ask(path, body);
			this.#keep(this.#first, secret);
			this.notice = undefined;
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

	/**
	 * If the journal is locked meanwhile, the next screen says how the change ended. The server finishes a change even if the
	 * connection breaks, so nothing was changed only if it says so, or if this request was never sent.
	 */
	async #change(what: "passphrase" | "key", path: string, body: object) {
		let end: "changed" | "kept" | "unsure" = "changed";
		try {
			await this.#send(path, { body, id: crypto.randomUUID() });
			this.#unsure.delete(what);
		} catch (error) {
			const isKnown = error instanceof ServerError && error.path === path && !["internal", "repeated"].includes(error.code);
			if (!isKnown) this.#unsure.add(what);
			end = this.#unsure.has(what) ? "unsure" : "kept";
			throw isKnown ? error : new ServerError(`${what}_unsure`);
		} finally {
			if (!this.isOpen) this.notice = `${what}_${end}`;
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
			if (code === "interrupted") return this.#left ? undefined : this.refresh(); // the server is still there
			state = { journal: "problem", problem: code };
		}
		if (secret !== this.#secret) return;
		if (this.#second && state.journal !== "open") {
			this.#keep(this.#first, null);
			this.#attend();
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
		const contact = () => void this.#contact().catch(() => {});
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
				}
				if (event === "lock") return this.#closeJournal();
				if (event === "quit") return this.#endSession("gone");
			}
			if (signal.aborted) return;
			this.covered = true;
			await this.#contact();
		} catch (error) {
			if (!signal.aborted && !(error instanceof ServerError && error.code === "interrupted")) this.#endSession("gone");
		}
		if (!signal.aborted) this.#attend();
	}

	/**
	 * Fails if the server cannot be reached, or if another program answers. A single failed request does not prove
	 * that the server is gone: browsers end all requests when the computer changes its network, even those that never leave
	 * the computer.
	 */
	#contact(): Promise<void> {
		this.#contacting ??= this.#tryContact().finally(() => (this.#contacting = undefined));
		return this.#contacting;
	}

	async #tryContact() {
		for (const pause of [...contactPauses, 0]) {
			try {
				const { proof } = await (await this.#send("/api/contact", { body: { page: this.#page }, keepalive: true })).json();
				if (proof === this.#proof) return;
				break;
			} catch (error) {
				const code = error instanceof ServerError ? error.code : "interrupted";
				if (this.#left || code === "unauthorized" || code === "locked") throw error;
				if (code !== "interrupted") break;
			}
			await new Promise((resolve) => setTimeout(resolve, pause));
		}
		this.#endSession("gone");
		throw new ServerError("gone");
	}

	/** The server still accepts changes until this page ends its stream, but waits at most two seconds for that. */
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
		this.#show("starting");
		this.#left = true;
		this.#attend();
		void this.#send("/api/goodbye", { body: { page: this.#page }, keepalive: true }).catch(() => {});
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
		this.view = view;
		flushSync(); // what was visible must be gone before the page does anything else
	}

	#refuseIfGone() {
		if (this.view === "gone") throw new ServerError("gone");
	}

	/**
	 * After a failure, updates the view and the session if needed, and then throws a ServerError. If id is given, the server
	 * notices when the browser sends the request again by itself.
	 */
	async #send(path: string, { secret = this.#secret, body, id, ...options }: { secret?: string | null; body?: object; id?: string } & Omit<RequestInit, "body"> = {}) {
		this.#refuseIfGone();
		if (body && this.covered && !presencePaths.includes(path)) {
			await this.#contact().catch((error) => {
				throw new ServerError(error.code, error.details, undefined, path);
			});
		}
		let response: Response;
		try {
			response = await fetch(path, {
				method: "POST",
				headers: { Authorization: `Bearer ${secret}`, ...(body && { "Content-Type": "application/json" }), ...(id && { "Idempotency-Key": id }) },
				body: body && JSON.stringify(body),
				...options,
			});
		} catch {
			if (!this.#left && !options.signal?.aborted && path !== "/api/contact") {
				this.covered = true;
				await this.#contact();
				this.#attend(); // the new stream confirms that the journal is still open
			}
			throw new ServerError("interrupted");
		}
		this.#refuseIfGone();
		if (response.ok) return response;
		const { error, ...details } = await response.json();
		if (details.seconds) this.#startWaiting(details.seconds);
		if (response.status === 401 && secret && secret === this.#second) {
			this.#keep(this.#first, null);
			this.#show("starting");
			this.#attend();
			await this.refresh();
		} else if (error === "unauthorized" && secret === this.#first) {
			this.#endSession("no_session");
		}
		throw new ServerError(error, details, undefined, path);
	}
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
