// Painel só em pt-BR: falha se sobrar QUALQUER caractere CJK visível em src (comentários ignorados).
import { readFileSync, readdirSync, statSync } from "node:fs";
import { join } from "node:path";

const SRC = new URL("../src/", import.meta.url).pathname;
const CJK = /[\u3000-\u303f\u3400-\u9fff\uff00-\uffef]/;

function walk(dir, out = []) {
  for (const f of readdirSync(dir)) {
    const p = join(dir, f);
    if (statSync(p).isDirectory()) walk(p, out);
    else if (/\.tsx?$/.test(f)) out.push(p);
  }
  return out;
}

let bad = 0;
for (const file of walk(SRC)) {
  const code = readFileSync(file, "utf8").replace(/\/\*[\s\S]*?\*\//g, (m) => m.replace(/[^\n]/g, " "));
  code.split("\n").forEach((line, i) => {
    const visible = line.replace(/(^|[^:"'`])\/\/.*$/, "$1");
    if (CJK.test(visible)) {
      console.error(`${file.slice(SRC.length)}:${i + 1}: ${line.trim()}`);
      bad++;
    }
  });
}
if (bad) {
  console.error(`check:i18n: ${bad} linha(s) com texto CJK visível`);
  process.exit(1);
}
console.log("check:i18n ok");
