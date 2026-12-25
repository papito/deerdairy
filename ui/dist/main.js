const message = document.getElementById("message");

const request = (method, path, secret) => fetch(path, { method, headers: { Authorization: `Bearer ${secret}` } });

const messages = {
	none: "There is no journal yet.",
	locked: "Your journal is locked.",
	problem: "Your journal cannot be opened.",
};

async function start() {
	const token = location.hash.slice(1);
	history.replaceState(null, "", "/");
	if (token) {
		const response = await request("POST", "/api/session", token);
		if (response.ok) sessionStorage.setItem("session", (await response.json()).secret);
	}
	const response = await request("GET", "/api/state", sessionStorage.getItem("session"));
	message.textContent = response.ok
		? messages[(await response.json()).journal]
		: "Please open Deer Dairy from its icon.";
}

start().catch(() => { message.textContent = "Deer Dairy is not running. Please open it from its icon."; });
