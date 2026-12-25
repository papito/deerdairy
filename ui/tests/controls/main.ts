import { mount } from "svelte";
import "../../src/design.css";
import { overwriteGetLocale, type Locale } from "../../src/paraglide/runtime.js";
import Controls from "./Controls.svelte";

overwriteGetLocale(() => document.documentElement.lang as Locale);
mount(Controls, { target: document.body });
