import { mount } from "svelte";
import App from "./App.svelte";
import "./design.css";
import { overwriteGetLocale, type Locale } from "./paraglide/runtime.js";
import { server } from "./server.svelte.ts";

overwriteGetLocale(() => document.documentElement.lang as Locale);
mount(App, { target: document.body });
void server.start();
