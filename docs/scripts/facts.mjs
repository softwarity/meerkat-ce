// The figures the prose quotes are not typed, they are READ: a page writes
// {{memory.idle}} and the build puts in what the CI measured last, a page
// writes {{features.built}} and the build counts FEATURES.md. A figure typed
// by hand is right on the day it is typed and nobody comes back for it - the
// home page said 37 MB at peak while the benchmark page beside it said 43.
import { readdir, readFile } from 'node:fs/promises';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
const ROOT = join(here, '..', '..');
// The same file the benchmark page renders (widgets/benchmark.component.ts):
// deploy-doc.yml puts the CI's latest run in public/bench/ before the build, and
// a build without it (on a laptop) reads the one the published site serves.
const BENCH_FILE = join(here, '..', 'public', 'bench', 'latest.json');
const BENCH_URL = 'https://meerkat.softwarity.dev/bench/latest.json';

async function latestBench() {
  try {
    return JSON.parse(await readFile(BENCH_FILE, 'utf8'));
  } catch {
    const res = await fetch(BENCH_URL, { signal: AbortSignal.timeout(8000) });
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    return res.json();
  }
}

async function memory() {
  try {
    const run = (await latestBench()).runs.find((r) => r.machine.arch === 'amd64');
    const mk = run.gateways.find((g) => g.name === 'meerkat');
    const day = new Date(run.date);
    const on = (locale) => day.toLocaleDateString(locale, { day: 'numeric', month: 'long', year: 'numeric', timeZone: 'UTC' });
    return { idle: Math.round(mk.memoryIdleMiB), peak: Math.round(mk.memoryPeakMiB), 'date.en': on('en-GB'), 'date.fr': on('fr-FR') };
  } catch (err) {
    // Offline, or no run published yet: the last figures somebody
    // checked, and a line saying so. A site build must not need the network.
    const fallback = JSON.parse(await readFile(join(here, 'facts-fallback.json'), 'utf8'));
    console.warn(`[facts] the latest benchmark could not be read (${err.message}): using facts-fallback.json`);
    return fallback.memory;
  }
}

async function features() {
  const count = { x: 0, '~': 0, ' ': 0 };
  for (const line of (await readFile(join(ROOT, 'FEATURES.md'), 'utf8')).split('\n')) {
    const m = line.match(/^\| \[(.)\] \| [A-Z0-9]+-\d+ \|/);
    if (m && m[1] in count) count[m[1]]++;
  }
  return { built: count.x, partial: count['~'], todo: count[' '] };
}

// The plug release the Enterprise image hands out, from the file the
// Dockerfile and go.mod are held to (plug_test.go).
async function plug() {
  const pin = JSON.parse(await readFile(join(ROOT, 'docker', 'plug.json'), 'utf8'));
  return { version: pin.version };
}

// What the test suites hold, counted from the sources rather than typed: the
// Go tests of the tree this site is built from (no node_modules walked), and
// the scenarios the Playwright suite plays.
async function tests() {
  let go = 0;
  for (const dir of ['cmd', 'internal', 'ee', 'telemetry', 'tools', '.']) {
    let files;
    try {
      files = dir === '.' ? await readdir(ROOT) : await readdir(join(ROOT, dir), { recursive: true });
    } catch {
      continue; // a tree without that directory (the public one has no ee)
    }
    for (const file of files) {
      if (!file.endsWith('_test.go')) continue;
      go += ((await readFile(join(ROOT, dir, file), 'utf8')).match(/^func Test/gm) || []).length;
    }
  }
  const scenarios = JSON.parse(await readFile(join(ROOT, 'e2e', 'scenarios.json'), 'utf8')).scenarios.length;
  return { go, scenarios };
}

export async function loadFacts() {
  const facts = { memory: await memory(), features: await features(), plug: await plug(), tests: await tests() };
  const flat = {};
  for (const [group, values] of Object.entries(facts)) {
    for (const [k, v] of Object.entries(values)) flat[`${group}.${k}`] = String(v);
  }
  console.log(`[facts] ${Object.entries(flat).map(([k, v]) => `${k}=${v}`).join(' ')}`);
  // An unknown name is a typo, and a typo must not ship as literal braces.
  return (raw, file) =>
    // A letter first: {{.Username}} is a Go template in a page about templates.
    raw.replace(/\{\{([a-z]+(?:\.[a-z]+)+)\}\}/g, (_, name) => {
      if (!(name in flat)) throw new Error(`${file}: unknown figure {{${name}}} - known: ${Object.keys(flat).join(', ')}`);
      return flat[name];
    });
}
