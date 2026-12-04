// The build empties webui/dist. Put back the file that keeps the directory in
// git, so go:embed finds it in a fresh checkout.
import { writeFileSync } from "node:fs";

writeFileSync(new URL("../../internal/webui/dist/.gitkeep", import.meta.url), "");
