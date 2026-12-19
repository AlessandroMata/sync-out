// Falha se algum t("<chinês>") não tiver tradução em pt.ts e translations.ts (EN).
import { readFileSync, readdirSync, statSync } from "node:fs";
import { join } from "node:path";

const SRC = new URL("../src/", import.meta.url).pathname;
const CJK = /[\u3400-\u9fff\uff00-\uffef]/;

function walk(dir, out = []) {
  for (const f of readdirSync(dir)) {
    const p = join(dir, f);
    if (statSync(p).isDirectory()) walk(p, out);
    else if (/\.tsx?$/.test(f)) out.push(p);
  }
  return out;
}

function keysOf(file) {
  const keys = [];
  for (const line of readFileSync(file, "utf8").split("\n")) {
    const m = line.match(/^\s*(?:"((?:[^"\\]|\\.)*)"|'((?:[^'\\]|\\.)*)'):/);
    if (m) keys.push(m[1] !== undefined ? JSON.parse(`"${m[1]}"`) : m[2].replace(/\\'/g, "'"));
  }
  return keys;
}

const en = keysOf(SRC + "i18n/translations.ts");
const pt = keysOf(SRC + "i18n/pt.ts");
const enSet = new Set(en);
const ptSet = new Set(pt);
let bad = 0;

for (const [name, list] of [["translations.ts", en], ["pt.ts", pt]]) {
  const seen = new Set();
  for (const k of list) {
    if (seen.has(k)) { console.error(`chave duplicada em ${name}: ${k}`); bad++; }
    seen.add(k);
  }
}

const used = new Map();
const re = /\bt\(\s*(?:"((?:[^"\\]|\\.)*)"|'((?:[^'\\]|\\.)*)'|`([^`]*)`)/g;
for (const file of walk(SRC)) {
  if (file.includes("/i18n/")) continue;
  const text = readFileSync(file, "utf8");
  for (const m of text.matchAll(re)) {
    const key = m[1] !== undefined ? JSON.parse(`"${m[1]}"`) : m[2] !== undefined ? m[2].replace(/\\'/g, "'") : m[3];
    if (CJK.test(key) && !used.has(key)) used.set(key, file.replace(SRC, ""));
  }
}

for (const [key, file] of used) {
  if (!ptSet.has(key)) { console.error(`falta pt: ${key}  (${file})`); bad++; }
  if (!enSet.has(key)) { console.error(`falta en: ${key}  (${file})`); bad++; }
}
for (const k of pt) if (!enSet.has(k)) { console.error(`pt sem en: ${k}`); bad++; }
for (const k of en) if (!ptSet.has(k)) { console.error(`en sem pt: ${k}`); bad++; }

if (bad) { console.error(`\ncheck:i18n falhou: ${bad} problema(s)`); process.exit(1); }
console.log(`check:i18n ok (${used.size} chaves usadas)`);
