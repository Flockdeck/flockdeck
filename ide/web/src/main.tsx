import { render } from "preact";
import "@fontsource/archivo/400.css";
import "@fontsource/archivo/600.css";
import "@fontsource/archivo/700.css";
import "@fontsource/red-hat-mono/400.css";
import "@fontsource/red-hat-mono/700.css";
import "./styles/tokens.css";
import "./styles/base.css";
import "./styles/controls.css";
import "./styles/placeholder.css";
import { App } from "./App.tsx";

render(<App />, document.getElementById("app")!);
