import { flushSync } from "svelte";
import { ServerError } from "./errors.ts";

type JournalState = "none" | "locked" | "open" | "problem";
type View = "starting" | "no_session" | JournalState | "gone";

const contactEvery = 60_000;
const activityEvery = 30_000;

/** Server is the only part of the page that talks to the server, and it decides what the page shows. */
class Server {
	view = $state<View>("starting");
	/** An open journal must be invisible until the server has confirmed that it is still open. */
	covered = $state(true);
	problem = $state("");
	needsApp = $state("");
	settingsProblem = $state<"damaged" | "unreadable">();

	#page = crypto.randomUUID().replaceAll("-", ""); // for this load of the page. A duplicated tab is another page.
	#first = sessionStorage.getItem("session");
	#second = sessionStorage.getItem("journal"); // only while the journal is unlocked in this tab
	#left = false; // the page was closed, or the browser keeps it for the Back button
	#stream?: AbortController;
	#contactTimer?: number;
	#activityTimer?: number;
	#moreActivity = false;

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
			if (document.visibilityState === "hidden") this.covered = true;
			this.#attend();
		});
		for (const type of ["input", "keydown", "pointerdown", "scroll"]) {
			addEventListener(type, () => this.#noteActivity(), { capture: true, passive: true });
		}
		if (token) await this.#startSession(token);
		if (this.#first) {
			this.#attend();
			await this.#refresh();
		} else if (this.view !== "gone") {
			this.#show("no_session");
		}
	}

	async createJournal(passphrase: string) {
		await this.#open("/api/journal", passphrase);
	}

	async unlock(passphrase: string) {
		await this.#open("/api/unlock", passphrase);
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
			const response = await this.#send("/api/session", { secret: token });
			this.#keep((await response.json()).secret, null);
		} catch {
			// This tab may still have an earlier session.
		}
	}

	async #open(path: string, passphrase: string) {
		try {
			const response = await this.#send(path, { body: { passphrase } });
			this.#keep(this.#first, (await response.json()).secret);
			this.#attend();
			this.#show("open");
		} catch (error) {
			// Another tab may have created the journal, or set it aside.
			if (error instanceof ServerError && ["journal_exists", "not_found"].includes(error.code)) await this.#refresh();
			throw error;
		}
	}

	async #refresh() {
		const secret = this.#secret;
		let state: { journal: JournalState; problem?: string; needsApp?: string; settings?: "damaged" | "unreadable" };
		try {
			state = await (await this.#send("/api/state")).json();
		} catch (error) {
			state = { journal: "problem", problem: error instanceof ServerError ? error.code : undefined };
		}
		if (secret !== this.#secret) return;
		if (this.#second && state.journal !== "open") {
			this.#keep(this.#first, null);
			this.#attend();
		}
		this.problem = state.problem ?? "";
		this.needsApp = state.needsApp ?? "";
		this.settingsProblem = state.settings;
		this.#show(state.journal);
	}

	/** Only a visible page keeps a stream open, because browsers limit the connections to one server. */
	#attend() {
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
				const { event } = JSON.parse(line);
				if (event === "accepted") this.covered = false;
				if (event === "lock") return this.#closeJournal();
				if (event === "quit") return this.#endSession("gone");
			}
			if (!signal.aborted) await this.#contact();
		} catch (error) {
			if (!signal.aborted && !(error instanceof ServerError && error.code === "interrupted")) this.#endSession("gone");
		}
		if (!signal.aborted) this.#attend();
	}

	#contact() {
		return this.#send("/api/contact", { body: { page: this.#page }, keepalive: true });
	}

	/** The server still accepts changes until this page ends its stream, but waits at most two seconds for that. */
	#closeJournal() {
		this.#show("locked");
		this.#keep(this.#first, null);
		this.#attend();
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
		if (this.view !== "open") return;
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

	get #secret() {
		return this.#second ?? this.#first;
	}

	#keep(first: string | null, second: string | null) {
		this.#first = first;
		this.#second = second;
		sessionStorage.clear();
		if (first) sessionStorage.setItem("session", first);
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

	/** After a failure, updates the view and the session if needed, and then throws a ServerError. */
	async #send(path: string, { secret = this.#secret, body, ...options }: { secret?: string | null; body?: object } & Omit<RequestInit, "body"> = {}) {
		this.#refuseIfGone();
		let response: Response;
		try {
			response = await fetch(path, {
				method: path === "/api/state" ? "GET" : "POST",
				headers: { Authorization: `Bearer ${secret}`, ...(body && { "Content-Type": "application/json" }) },
				body: body && JSON.stringify(body),
				...options,
			});
		} catch {
			// Browsers also end requests for other reasons, for example when the page is reloaded.
			if (path === "/api/contact") this.#endSession("gone");
			else if (!this.#left && !options.signal?.aborted) await this.#contact();
			throw new ServerError("interrupted");
		}
		this.#refuseIfGone();
		if (response.ok) return response;
		const { error, seconds } = await response.json();
		if (response.status === 401 && secret && secret === this.#second) {
			this.#keep(this.#first, null);
			this.#show("starting");
			this.#attend();
			await this.#refresh();
		} else if (error === "unauthorized" && secret === this.#first) {
			this.#endSession("no_session");
		}
		throw new ServerError(error, seconds);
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
