// Two faces. Space Grotesk sets anything that is a label, because its slightly
// odd technical shapes are what stop a page of monospace from reading as a
// terminal emulator. JetBrains Mono sets every figure, so a price that changes
// by one digit does not move the three next to it.
import "@fontsource/space-grotesk/500.css";
import "@fontsource/space-grotesk/700.css";
import "@fontsource/jetbrains-mono/400.css";
import "@fontsource/jetbrains-mono/500.css";
import "./styles/dash.scss";
import "./styles/candles.scss";

import "./scripts/clock.js";
import "./scripts/live.js";
import "./scripts/rebuild.js";
import "./scripts/tip.js";
import "./scripts/pond.js";
import "./scripts/candles.js";
