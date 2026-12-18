import { afterNextRender, Component, computed, ElementRef, inject, signal, viewChild } from '@angular/core';
import { MatButtonModule } from '@angular/material/button';
import { MAT_DIALOG_DATA, MatDialogModule, MatDialogRef } from '@angular/material/dialog';
import { MatIconModule } from '@angular/material/icon';
import { MatMenuModule } from '@angular/material/menu';
import { EditorState } from '@codemirror/state';
import { catppuccin, editorSurface } from '../shared/catppuccin';
import { saveKey } from '../shared/editor-keys';
import { EditorView } from '@codemirror/view';
import { basicSetup } from 'codemirror';
import { Role } from '../api.service';
import { ROLE_SYNTAX, TEMPLATE_COLORS, templateHighlight, TPL_COLORS } from './template-highlight';
import { TplCodeComponent } from './tpl-code.component';
import { defaultRoleExprFor, runRoleExpr } from './role-expr';

export interface RoleExprData {
  expr: string;
  roles: Role[];
  // What the OTHER routes already send. Most estates want the same shape on
  // most of their services, and writing it 150 times is not a design: take the
  // one the service next door uses, change the tag, done.
  others?: { name: string; expr: string }[];
  // The route's mapping of the roles its spec declares onto catalogue roles
  // (declared name to catalogue name), for .Declared. Absent, the route maps
  // nothing and .Declared keeps nothing.
  roleMap?: Record<string, string>;
}

// Shapes to start from. Each one narrows AND rewrites, because that is what a
// real one does - an example that only filters leaves the reader to invent the
// half that saves the bytes. TAGNAME is a hole on purpose: it lands SELECTED in
// the editor, so the next keystroke replaces it.
const SHAPES: { label: string; pipe: string }[] = [
  { label: $localize`:@@One_tag_shape:One tag`, pipe: '.Keep "tag:TAGNAME" | cutHead "ROLE_"' },
  { label: $localize`:@@Two_tags_shape:Two tags`, pipe: '.Keep "tag:TAGNAME" "tag:OTHERTAG" | cutHead "ROLE_"' },
  { label: $localize`:@@Tag_plus_named_roles_shape:A tag plus named roles`, pipe: '.Keep "tag:TAGNAME" "ROLE_USER" "ROLE_ADMIN" | cutHead "ROLE_"' },
  { label: $localize`:@@Everything_except_one_tag_shape:Everything except one tag`, pipe: '.Drop "tag:TAGNAME" | cutHead "ROLE_"' },
  { label: $localize`:@@With_this_service_own_prefix_shape:With this service's own prefix`, pipe: '.Keep "tag:TAGNAME" | cutHead "ROLE_" | addHead "app:"' },
  { label: $localize`:@@Everything_untouched_shape:Everything, untouched`, pipe: '' },
  { label: $localize`:@@Roles_the_application_declares_shape:The roles the application declares`, pipe: '.Declared' },
];

// The same shapes, twice: what changes between an upstream reading a header and
// one parsing a body is the last verb, and nothing else.
function shapes(tail: string): { label: string; expr: string }[] {
  return SHAPES.map((s) => ({ label: s.label, expr: `{{.Roles | ${s.pipe ? s.pipe + ' | ' : ''}${tail}}}` }));
}

const CSV_SHAPES = shapes('join ","');
const JSON_SHAPES = shapes('json');

// One value instead of a list: an application with levels of its own (Grafana's
// Admin, Editor, Viewer) or a claim that is the same for everyone the route lets
// in. The template decides, and a selection that keeps nothing is false.
const VALUE_SHAPES: { label: string; expr: string }[] = [
  { label: $localize`:@@Admin_or_Viewer_by_one_role_shape:Admin or Viewer, by one role`, expr: '{{if .Roles | .Keep "ROLE_ADMIN"}}Admin{{else}}Viewer{{end}}' },
  {
    label: $localize`:@@Three_levels_by_role_then_tag_shape:Three levels, by role then tag`,
    expr: '{{if .Roles | .Keep "ROLE_ADMIN"}}Admin{{else if .Roles | .Keep "tag:TAGNAME"}}Editor{{else}}Viewer{{end}}',
  },
  { label: $localize`:@@Same_value_for_everyone_shape:The same value for everyone`, expr: '["admin"]' },
];

const HOLE = 'TAGNAME';

const highlight = templateHighlight(ROLE_SYNTAX);

// What a route sends as roles, written as a pipeline.
//
// It replaced three switches (a JSON toggle, a prefix to trim, a tag filter)
// because every estate wants a different shape and no set of switches was ever
// going to cover them. The weight is the point: 320 roles is 9 KB of header on
// every request for a service that uses three, and some servers refuse a header
// that size outright.
//
// The dialog carries its own documentation: the syntax is not guessable, and
// `tag:` in particular is ours - nothing outside Meerkat would suggest it.
@Component({
  selector: 'app-role-expr-dialog',
  imports: [MatButtonModule, MatDialogModule, MatIconModule, MatMenuModule, TplCodeComponent],
  styles: [
    `
      :host {
        display: block;
      }
      /* The expression on the left, what the verbs mean on the right. The
         documentation is what made this dialog tall - beside the editor it
         costs nothing, and it is READ while typing rather than scrolled to. */
      .cols {
        display: grid;
        grid-template-columns: minmax(0, 1.1fr) minmax(0, 1fr);
        gap: 22px;
      }
      @media (max-width: 900px) {
        .cols {
          grid-template-columns: minmax(0, 1fr);
        }
      }
      .bar {
        display: flex;
        align-items: center;
        justify-content: flex-end;
        margin-bottom: 6px;
      }
      .menu-head {
        padding: 8px 16px 2px;
        font-size: 0.72rem;
        letter-spacing: 0.04em;
        text-transform: uppercase;
        color: var(--mat-sys-on-surface-variant);
      }
      .opt-label {
        display: block;
        line-height: 1.35;
      }
      .opt-expr {
        display: block;
        font-family: var(--mk-mono);
        font-size: 0.72rem;
        line-height: 1.35;
        color: var(--mat-sys-on-surface-variant);
      }
      .tags {
        margin-top: 4px;
      }
      .editor {
        border: 1px solid var(--mat-sys-outline-variant);
        border-radius: 8px;
        overflow: hidden;
      }
      .editor:focus-within {
        border-color: var(--mat-sys-primary);
      }
      .out {
        margin-top: 10px;
        border-radius: 8px;
        padding: 8px 10px;
        background: var(--mat-sys-surface-container);
      }
      .out.err {
        background: color-mix(in srgb, var(--mat-sys-error) 12%, transparent);
        color: var(--mat-sys-error);
      }
      /* Over the ceiling: the expression still saves, the requests will not. */
      .out.heavy {
        background: color-mix(in srgb, var(--mat-sys-error) 12%, transparent);
      }
      .limit {
        display: flex;
        align-items: flex-start;
        gap: 6px;
        margin-top: 8px;
        font-size: 0.74rem;
        line-height: 1.45;
        color: var(--mat-sys-on-surface-variant);
      }
      .out.heavy .limit {
        color: var(--mat-sys-error);
      }
      .out-head {
        display: flex;
        align-items: center;
        gap: 6px;
        font-size: 0.74rem;
        color: var(--mat-sys-on-surface-variant);
        margin-bottom: 5px;
      }
      .out.err .out-head {
        color: var(--mat-sys-error);
      }
      .out-body {
        margin: 0;
        font-family: var(--mk-mono);
        font-size: 0.78rem;
        line-height: 1.5;
        white-space: pre-wrap;
        word-break: break-word;
      }
      .weight {
        font-weight: 600;
      }
      dl {
        margin: 0;
        font-size: 0.8rem;
        line-height: 1.55;
        color: var(--mat-sys-on-surface-variant);
      }
      dt {
        margin-top: 7px;
      }
      dd {
        margin: 0 0 0 14px;
      }
      code {
        font-family: var(--mk-mono);
        background: var(--mat-sys-surface-container-high);
        border-radius: 4px;
        padding: 1px 5px;
      }
      mat-icon {
        font-size: 15px;
        width: 15px;
        height: 15px;
      }
    `,
  ],
  template: `
    <h2 mat-dialog-title i18n="@@Roles_sent_to_this_service">Roles sent to this service</h2>
    <mat-dialog-content>
      <div class="cols">
        <div>
          <!-- Nobody writes this from scratch on 150 routes: start from a
               common shape, or from what the service next door already sends. -->
          <div class="bar">
            <button matButton [matMenuTriggerFor]="starters">
              <mat-icon>content_copy</mat-icon>
              <ng-container i18n="@@Start_from">Start from</ng-container>
            </button>
            <mat-menu #starters="matMenu">
              <button mat-menu-item [matMenuTriggerFor]="csv" i18n="@@Comma_separated">Comma-separated</button>
              <button mat-menu-item [matMenuTriggerFor]="jsonArray" i18n="@@JSON_array">JSON array</button>
              <button mat-menu-item [matMenuTriggerFor]="oneValue" i18n="@@One_value">One value</button>
              @if (reuse().length) {
                <div class="menu-head" i18n="@@Already_sent_by">Already sent by</div>
                @for (r of reuse(); track r.expr) {
                  <button mat-menu-item (click)="use(r.expr)">
                    <span class="opt-label">{{ r.label }}</span>
                    <span class="opt-expr">{{ r.expr }}</span>
                  </button>
                }
              }
            </mat-menu>
            <mat-menu #csv="matMenu">
              @for (p of CSV_SHAPES; track p.expr) {
                <button mat-menu-item (click)="use(p.expr)">
                  <span class="opt-label">{{ p.label }}</span>
                  <span class="opt-expr">{{ p.expr }}</span>
                </button>
              }
            </mat-menu>
            <mat-menu #jsonArray="matMenu">
              @for (p of JSON_SHAPES; track p.expr) {
                <button mat-menu-item (click)="use(p.expr)">
                  <span class="opt-label">{{ p.label }}</span>
                  <span class="opt-expr">{{ p.expr }}</span>
                </button>
              }
            </mat-menu>
            <mat-menu #oneValue="matMenu">
              @for (p of VALUE_SHAPES; track p.expr) {
                <button mat-menu-item (click)="use(p.expr)">
                  <span class="opt-label">{{ p.label }}</span>
                  <span class="opt-expr">{{ p.expr }}</span>
                </button>
              }
            </mat-menu>
          </div>

          <div class="editor" #host></div>

          @if (error(); as e) {
            <div class="out err">
              <div class="out-head"><mat-icon>error_outline</mat-icon><span i18n="@@This_expression_cannot_be_saved">This expression cannot be saved</span></div>
              <pre class="out-body">{{ e }}</pre>
            </div>
          } @else {
            <div class="out" [class.heavy]="bytes() >= LIMIT">
              <div class="out-head">
                <mat-icon>play_arrow</mat-icon>
                <span i18n="@@Sent_on_every_request">
                  Sent on every request:
                  <span class="weight">{{ count() }} roles, {{ bytes() }} bytes</span> of header
                </span>
              </div>
              <!-- The answer, in the editor's own colours: what came from the
                   catalogue reads as data, what the expression wrote around it
                   reads as the literal it was typed as. -->
              <pre class="out-body">@for (t of sampleParts(); track $index) {<span [style.color]="t.color">{{ t.text }}</span>}</pre>
              <!-- The number above means nothing without what it is measured
                   against: 8 KB is where the usual servers stop, and a request
                   that crosses it is refused before the application sees it. -->
              <div class="limit">
                @if (bytes() >= LIMIT) {
                  <mat-icon>warning</mat-icon>
                  <span i18n="@@Header_limit_past">
                    Past <strong>8 KB</strong>, the default header limit of Apache, Tomcat and nginx:
                    requests will be refused with a 431 or a 400. Narrow it down.
                  </span>
                } @else {
                  <span i18n="@@Header_limit_default">
                    8 KB is the default header limit of Apache, Tomcat and nginx.
                  </span>
                }
              </div>
            </div>
          }
        </div>

        <dl>
          <dt><code tpl=".Roles" [syntax]="SYNTAX"></code></dt>
          <dd i18n="@@Roles_verb_doc">the roles the user holds, unchanged.</dd>

          <dt i18n="@@Keep_drop_verbs"><code [tpl]="KEEP" [syntax]="SYNTAX"></code> and <code [tpl]="DROP" [syntax]="SYNTAX"></code></dt>
          <dd i18n="@@Keep_drop_verb_doc">
            keep (or remove) the roles the selectors name. <code tpl="&quot;tag:BILLING&quot;" [syntax]="SYNTAX"></code> is a
            <strong>catalogue tag</strong>; anything else is a role name. <strong>A role matching any selector counts</strong>.
            @if (tags().length) {
              <div class="tags">In this catalogue: <code [style.color]="TAG_COLOR">{{ tags().join(', ') }}</code></div>
            }
          </dd>

          <dt>
            <code tpl="cutHead &quot;ROLE_&quot;" [syntax]="SYNTAX"></code>,
            <code tpl="cutTail &quot;_V2&quot;" [syntax]="SYNTAX"></code>
          </dt>
          <dd i18n="@@Cut_verb_doc">remove that prefix or suffix from each name that has it.</dd>

          <dt>
            <code tpl="addHead &quot;app:&quot;" [syntax]="SYNTAX"></code>,
            <code tpl="addTail &quot;:ro&quot;" [syntax]="SYNTAX"></code>
          </dt>
          <dd i18n="@@Add_verb_doc">add that prefix or suffix to each name.</dd>

          <dt><code tpl=".Declared" [syntax]="SYNTAX"></code></dt>
          <dd i18n="@@Declared_verb_doc">
            the roles declared in the application's OpenAPI spec that the user holds through the mapping,
            under the <strong>application's own names</strong>. The mapping is set on Endpoint security.
            @if (!maps) {
              This route maps none yet: it keeps nothing.
            }
          </dd>

          <dt><code tpl="lower" [syntax]="SYNTAX"></code>, <code tpl="upper" [syntax]="SYNTAX"></code></dt>
          <dd i18n="@@Case_verb_doc">change the case.</dd>

          <dt><code tpl="join &quot;,&quot;" [syntax]="SYNTAX"></code>, <code tpl="json" [syntax]="SYNTAX"></code></dt>
          <dd i18n="@@Join_verb_doc">
            how the list is written: separated, or a JSON array. End the pipeline with one of them.
          </dd>

          <dt><code [tpl]="IF_ELSE" [syntax]="SYNTAX"></code></dt>
          <dd i18n="@@If_verb_doc">
            gives <strong>one value</strong> instead of a list, such as Grafana's Admin, Editor or Viewer. A
            selection that keeps nothing is false.
            <a href="https://meerkat.softwarity.dev/docs/auth/service-jwt#the-shape-of-the-roles" target="_blank" rel="noopener"
              >The full syntax, and shapes written for real applications</a
            >.
          </dd>
        </dl>
      </div>
    </mat-dialog-content>
    <mat-dialog-actions align="end">
      <button matButton (click)="ref.close()" i18n="@@Cancel">Cancel</button>
      <button matButton="tonal" [disabled]="!!error()" (click)="apply()" i18n="@@Apply">Apply</button>
    </mat-dialog-actions>
  `,
})
export class RoleExprDialogComponent {
  protected readonly data = inject<RoleExprData>(MAT_DIALOG_DATA);
  protected readonly ref = inject(MatDialogRef<RoleExprDialogComponent, string | undefined>);
  private readonly host = viewChild.required<ElementRef<HTMLDivElement>>('host');

  protected readonly error = signal('');
  protected readonly sample = signal('');
  protected readonly count = signal(0);
  protected readonly bytes = signal(0);
  // Written here rather than inline: Angular reads { and } as control flow.
  protected readonly KEEP = '.Keep "tag:BILLING" "ROLE_USER"';
  protected readonly IF_ELSE = '{{if .Roles | .Keep "ROLE_ADMIN"}}Admin{{else}}Viewer{{end}}';
  protected readonly VALUE_SHAPES = VALUE_SHAPES;
  protected readonly DROP = '.Drop "tag:OTHER"';
  // The declared shape only where it can give something: on a route that maps
  // nothing it keeps nothing, and a starter that empties the list is a trap.
  protected readonly maps = Object.keys(this.data.roleMap ?? {}).length > 0;
  protected readonly CSV_SHAPES = this.maps ? CSV_SHAPES : CSV_SHAPES.filter((p) => !p.expr.includes('.Declared'));
  protected readonly JSON_SHAPES = this.maps ? JSON_SHAPES : JSON_SHAPES.filter((p) => !p.expr.includes('.Declared'));
  protected readonly SYNTAX = ROLE_SYNTAX;
  protected readonly TAG_COLOR = TPL_COLORS.tag;
  // Where the usual servers stop for ONE header: Apache LimitRequestFieldSize,
  // Tomcat maxHttpHeaderSize and nginx large_client_header_buffers all default
  // to 8192 bytes. Past it the request dies at the door, not in the code.
  protected readonly LIMIT = 8192;

  // The rendered answer, cut the way the editor cuts an expression: the names
  // that came from the catalogue in the colour of .Roles, the punctuation the
  // expression wrote around them in the colour of the literal it was typed as.
  protected readonly sampleParts = computed(() => splitResult(this.sample()));

  // The tags this catalogue actually carries. Without them `tag:` is a syntax
  // with nothing to put in it: nobody remembers thirty tag names.
  protected readonly tags = signal<string[]>([]);

  // What the other routes already send, one entry per DISTINCT expression: on
  // an estate that shapes its roles the same way everywhere, the same line
  // repeated forty times is one choice, not forty.
  protected readonly reuse = signal<{ expr: string; label: string }[]>([]);

  private view?: EditorView;

  constructor() {
    this.tags.set([...new Set(this.data.roles.flatMap((r) => r.tags ?? []))].sort());
    this.reuse.set(groupByExpr(this.data.others ?? [], this.data.expr));

    afterNextRender(() => {
      this.view = new EditorView({
        state: EditorState.create({
          doc: this.data.expr || defaultRoleExprFor(this.data.roleMap),
          extensions: [
            basicSetup,
            catppuccin(),
            editorSurface,
            highlight,
            EditorView.lineWrapping,
            EditorView.theme({ '&': { maxHeight: '160px' }, ...TEMPLATE_COLORS, '.cm-content': { minHeight: '60px' } }),
            EditorView.updateListener.of((u) => {
              if (u.docChanged) this.evaluate(u.state.doc.toString());
            }),
            // As the Apply button: not while the expression does not parse.
            saveKey(() => {
              if (!this.error()) this.apply();
            }),
          ],
        }),
        parent: this.host().nativeElement,
      });
      this.evaluate(this.view.state.doc.toString());
    });
  }

  // Take a shape as the new expression, with its hole selected so the tag name
  // is the first thing typed.
  protected use(expr: string): void {
    const v = this.view;
    if (!v) return;
    const hole = expr.indexOf(HOLE);
    v.dispatch({
      changes: { from: 0, to: v.state.doc.length, insert: expr },
      selection: hole < 0 ? { anchor: expr.length } : { anchor: hole, head: hole + HOLE.length },
    });
    v.focus();
  }

  // Evaluated in the browser, on the real catalogue. It mirrors the gateway's
  // verbs rather than calling it: this is a preview of a shape, not of a
  // decision, and the round trip on every keystroke would be worse than the
  // duplication. What CANNOT be judged here - a broken expression - is refused
  // by the server on save anyway.
  private evaluate(expr: string): void {
    try {
      const names = this.data.roles.map((r) => r.name);
      const tagsOf = new Map(this.data.roles.map((r) => [r.name, r.tags ?? []]));
      const out = runRoleExpr(expr, names, tagsOf, this.data.roleMap);
      this.error.set('');
      this.sample.set(out.text.length > 400 ? out.text.slice(0, 400) + '...' : out.text);
      this.count.set(out.count);
      this.bytes.set(out.text.length);
    } catch (e) {
      this.error.set(e instanceof Error ? e.message : String(e));
    }
  }

  protected apply(): void {
    this.ref.close(this.view?.state.doc.toString() ?? '');
  }
}

// A role name as it comes out: letters, digits, and the punctuation a head or
// tail may carry. Everything BETWEEN two of them was written by the expression
// - the separator, the brackets, the quotes of a JSON array - which is exactly
// the split worth colouring: what the catalogue holds, and what costs bytes
// around it.
const RESULT_ITEM = /[A-Za-z0-9_.:-]+/g;

function splitResult(text: string): { text: string; color: string }[] {
  const out: { text: string; color: string }[] = [];
  let at = 0;
  for (const m of text.matchAll(RESULT_ITEM)) {
    const from = m.index ?? 0;
    if (from > at) out.push({ text: text.slice(at, from), color: TPL_COLORS.str });
    out.push({ text: m[0], color: TPL_COLORS.field });
    at = from + m[0].length;
  }
  if (at < text.length) out.push({ text: text.slice(at), color: TPL_COLORS.str });
  return out;
}

// The other routes' expressions, one entry per distinct one, labelled by who
// sends it. Past three names the list becomes noise, so it counts instead. The
// current expression is left out: offering someone what they already have is a
// menu entry that does nothing.
function groupByExpr(others: { name: string; expr: string }[], current: string): { expr: string; label: string }[] {
  const byExpr = new Map<string, string[]>();
  for (const o of others) {
    const expr = o.expr.trim();
    if (!expr || expr === current.trim()) continue;
    byExpr.set(expr, [...(byExpr.get(expr) ?? []), o.name]);
  }
  return [...byExpr]
    .sort((a, b) => b[1].length - a[1].length)
    .map(([expr, names]) => ({
      expr,
      label: names.length > 3 ? `${names.slice(0, 3).join(', ')} +${names.length - 3}` : names.join(', '),
    }));
}
