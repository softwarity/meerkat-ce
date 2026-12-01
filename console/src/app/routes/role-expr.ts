// The roles expression of a route, run in the browser: what the gateway's
// template would send for a set of roles. Kept apart from the dialog that
// edits it, so the route editor can show the result without loading the
// dialog and its code editor.

// What a route sends when its roles attribute has no expression of its own
// and it maps the roles its spec declares: the application gets its own names
// back, and only the ones the person holds. The server's routing.RoleExprDeclared.
export const DECLARED_ROLE_EXPR = '{{.Roles | .Declared | join ","}}';
export const PLAIN_ROLE_EXPR = '{{join "," .Roles}}';

// The default the gateway applies to a route: the declared one as soon as the
// route maps anything, the whole list otherwise.
export function defaultRoleExprFor(roleMap: Record<string, string> | undefined): string {
  return roleMap && Object.keys(roleMap).length ? DECLARED_ROLE_EXPR : PLAIN_ROLE_EXPR;
}

// A reader for the same template the gateway runs. Deliberately narrow: it
// understands the verbs, the text around the actions and if / else if / else,
// and nothing else, so anything it cannot read is left for the server to judge
// on save.
// roleMap (declared name to catalogue name) is what .Declared reads; without
// it, .Declared keeps nothing.
export function runRoleExpr(
  expr: string,
  roles: string[],
  tagsOf: Map<string, string[]>,
  roleMap?: Record<string, string>,
): { text: string; count: number } {
  const src = expr.trim();
  if (!src) return { text: roles.join(','), count: roles.length };
  const nodes = parseTemplate(src);
  // The usual shape, one pipeline and nothing around it, counts the roles it
  // sends. A template that DECIDES - a fixed value, an if - sends one value,
  // or nothing.
  if (nodes.length === 1 && nodes[0].kind === 'pipe') {
    const out = runPipeline(nodes[0].body, roles, tagsOf, roleMap);
    return { text: out.text ?? out.list.join(','), count: out.list.length };
  }
  const text = render(nodes, roles, tagsOf, roleMap);
  return { text, count: text ? 1 : 0 };
}

type TplNode =
  | { kind: 'text'; text: string }
  | { kind: 'pipe'; body: string }
  | { kind: 'if'; branches: { cond: string; then: TplNode[] }[]; otherwise: TplNode[] };

// Text and {{actions}}, nested on if / else if / else / end.
function parseTemplate(src: string): TplNode[] {
  const tokens: ({ text: string } | { action: string })[] = [];
  let at = 0;
  for (const m of src.matchAll(/\{\{-?\s*([\s\S]*?)\s*-?\}\}/g)) {
    const from = m.index ?? 0;
    if (from > at) tokens.push({ text: src.slice(at, from) });
    tokens.push({ action: m[1].trim() });
    at = from + m[0].length;
  }
  if (at < src.length) tokens.push({ text: src.slice(at) });

  let i = 0;
  const block = (closers: string[]): { nodes: TplNode[]; closer: string } => {
    const nodes: TplNode[] = [];
    while (i < tokens.length) {
      const t = tokens[i++];
      if ('text' in t) {
        nodes.push({ kind: 'text', text: t.text });
        continue;
      }
      const a = t.action;
      const word = a.split(/\s+/)[0];
      if (closers.includes(word)) return { nodes, closer: a };
      if (word === 'if') {
        const branches = [{ cond: a.slice(2).trim(), then: [] as TplNode[] }];
        let otherwise: TplNode[] = [];
        let current = branches[0];
        for (;;) {
          const inner = block(['else', 'end']);
          current.then = inner.nodes;
          if (inner.closer === 'end') break;
          const rest = inner.closer.slice(4).trim();
          if (rest.startsWith('if ')) {
            current = { cond: rest.slice(3).trim(), then: [] };
            branches.push(current);
            continue;
          }
          otherwise = block(['end']).nodes;
          break;
        }
        nodes.push({ kind: 'if', branches, otherwise });
        continue;
      }
      if (word === 'end' || word === 'else') throw new Error(`${word} without if`);
      nodes.push({ kind: 'pipe', body: a });
    }
    if (closers.length) throw new Error('if without end');
    return { nodes, closer: '' };
  };
  return block([]).nodes;
}

function render(
  nodes: TplNode[],
  roles: string[],
  tagsOf: Map<string, string[]>,
  roleMap?: Record<string, string>,
): string {
  let out = '';
  for (const n of nodes) {
    if (n.kind === 'text') out += n.text;
    else if (n.kind === 'pipe') {
      const r = runPipeline(n.body, roles, tagsOf, roleMap);
      out += r.text ?? r.list.join(',');
    } else {
      // A selection is true when it keeps something, as in Go's templates.
      const hit = n.branches.find((b) => {
        const r = runPipeline(b.cond, roles, tagsOf, roleMap);
        return r.text !== null ? r.text !== '' : r.list.length > 0;
      });
      out += render(hit ? hit.then : n.otherwise, roles, tagsOf, roleMap);
    }
  }
  return out;
}

// One pipeline: the list it leaves, and the text when it ends with join or json.
function runPipeline(
  body: string,
  roles: string[],
  tagsOf: Map<string, string[]>,
  roleMap?: Record<string, string>,
): { list: string[]; text: string | null } {
  let list = [...roles];
  let text: string | null = null;

  for (const rawStage of splitPipeline(body)) {
    const stage = rawStage.trim();
    if (!stage || stage === '.Roles') continue;
    const [verb, ...rest] = tokenize(stage);
    const args = rest.map(unquote);
    switch (verb) {
      case '.Keep':
      case '.Drop': {
        const wanted = new Set(args.filter((a) => !a.startsWith('tag:')));
        const tags = new Set(args.filter((a) => a.startsWith('tag:')).map((a) => a.slice(4)));
        const hit = (r: string) => wanted.has(r) || (tagsOf.get(r) ?? []).some((t) => tags.has(t));
        list = list.filter((r) => (verb === '.Keep' ? hit(r) : !hit(r)));
        break;
      }
      // The declared roles whose catalogue role is held, under the
      // application's name: sorted, each once, as the gateway does it.
      case '.Declared': {
        const held = new Set(list);
        const out = new Set<string>();
        for (const [declared, target] of Object.entries(roleMap ?? {})) if (held.has(target)) out.add(declared);
        list = [...out].sort();
        break;
      }
      case 'cutHead':
        list = list.map((r) => (r.startsWith(args[0]) ? r.slice(args[0].length) : r));
        break;
      case 'cutTail':
        list = list.map((r) => (r.endsWith(args[0]) ? r.slice(0, -args[0].length) : r));
        break;
      case 'addHead':
        list = list.map((r) => args[0] + r);
        break;
      case 'addTail':
        list = list.map((r) => r + args[0]);
        break;
      case 'lower':
        list = list.map((r) => r.toLowerCase());
        break;
      case 'upper':
        list = list.map((r) => r.toUpperCase());
        break;
      case 'join':
        text = list.join(args[0] ?? ',');
        break;
      case 'json':
        text = JSON.stringify(list);
        break;
      default:
        throw new Error(`unknown verb ${verb}`);
    }
  }
  return { list, text };
}

// The pipeline's stages, splitting on | outside quotes.
function splitPipeline(body: string): string[] {
  const out: string[] = [];
  let current = '';
  let quoted = false;
  for (const ch of body) {
    if (ch === '"') quoted = !quoted;
    if (ch === '|' && !quoted) {
      out.push(current);
      current = '';
      continue;
    }
    current += ch;
  }
  out.push(current);
  return out;
}

function tokenize(stage: string): string[] {
  return stage.match(/"[^"]*"|\S+/g) ?? [];
}

function unquote(token: string): string {
  return token.startsWith('"') && token.endsWith('"') ? token.slice(1, -1) : token;
}
