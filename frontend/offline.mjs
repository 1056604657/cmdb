// Inline only synthetic test fixtures and the compiled application. No remote endpoints.
import { readFileSync, writeFileSync } from "node:fs";
const snapshot = JSON.parse(readFileSync(process.argv[2], "utf8"));
if (!snapshot["me/permissions"].scopes.every((s) => s.demo))
  throw Error("Only synthetic fixtures are allowed");
let html = readFileSync("dist/index.html", "utf8");
const asset = (p) => readFileSync("dist" + p, "utf8");
html = html.replace(
  /<link[^>]*href="([^"]+\.css)"[^>]*>/,
  (_, path) => "<style>" + asset(path) + "</style>",
);
const script = html.match(/<script[^>]*src="([^"]+\.js)"[^>]*><\/script>/);
html = html
  .replace(script[0], "")
  .replace(/^[ \t]+$/gm, "")
  .replace(
    "</body>",
    () =>
      "<script>window.CMDB_MOCK=" +
      JSON.stringify(snapshot).replaceAll("<", "\\u003c") +
      '</script><script type="module">' +
      asset(script[1]).replaceAll("</script", "<\\/script") +
      "</script></body>",
  );
writeFileSync(process.argv[3], html);
