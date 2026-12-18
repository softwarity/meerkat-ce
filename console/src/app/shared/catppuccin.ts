import { catppuccinLatte, catppuccinMacchiato } from '@catppuccin/codemirror';
import { Compartment, Extension, Prec } from '@codemirror/state';
import { EditorView, ViewPlugin } from '@codemirror/view';

// The colours every editor in this console writes with: Catppuccin, from
// the flavour's OWN package (codemirror.catppuccin.com).
//
// It replaced a hand-written mapping of the same palette, and the package won
// on coverage rather than on size: it themes the search panel, the tooltips,
// the autocomplete and the search matches, which this console actually uses -
// the configuration screen opens a search panel, the respond editor completes
// as you type - and every one of those was left wearing the browser's own
// colours by the hand-rolled version.
//
// ONE source for all of them, which is the point. The product already learned
// this in a smaller way: template-highlight.ts says it about its own six
// colours, and was itself written in Macchiato back when nothing else had a
// flavour at all. A verb that is peach in the role editor and something else
// in a YAML two screens away reads as two products.
//
// Latte in light, Macchiato in dark: the flavours the console's own theme is
// made of. The flavour sits in a compartment, and each editor follows the
// scheme while it is open - an editor left in Macchiato on a page that just
// turned light is a dark slab of text on a pale card.
const flavour = new Compartment();
const DARK = typeof matchMedia === 'undefined' ? null : matchMedia('(prefers-color-scheme: dark)');

// What <html> resolves to NOW. Read off the document rather than injected:
// an extension is built outside any injection context, and color-scheme is
// the one switch (ColorSchemeService writes it, index.html before it).
function darkNow(): boolean {
  if (typeof document === 'undefined') return true;
  const scheme = getComputedStyle(document.documentElement).colorScheme;
  if (scheme.includes('light') && scheme.includes('dark')) return DARK?.matches ?? true;
  return !scheme.includes('light');
}

const flavourOf = (dark: boolean) => (dark ? catppuccinMacchiato : catppuccinLatte);

const followScheme = ViewPlugin.define((view) => {
  let dark = darkNow();
  const sync = () => {
    const now = darkNow();
    if (now === dark) return;
    dark = now;
    view.dispatch({ effects: flavour.reconfigure(flavourOf(now)) });
  };
  // The choice is an inline style on <html>, the system's is a media query.
  const watch = new MutationObserver(sync);
  watch.observe(document.documentElement, { attributes: true, attributeFilter: ['style'] });
  DARK?.addEventListener('change', sync);
  return {
    destroy() {
      watch.disconnect();
      DARK?.removeEventListener('change', sync);
    },
  };
});

// A function, so the flavour is the one in force when the editor is built.
export function catppuccin(): Extension {
  return [flavour.of(flavourOf(darkNow())), followScheme];
}


// The BACKGROUND is the console's, not the theme's, and every editor adds this
// after the theme above.
//
// The editors sit inside cards and drawers that follow --mat-sys-*, and an
// installation chooses its own palette (THEME-01). A base colour imported from
// a syntax theme is the one thing that would show the seam - so Catppuccin owns
// the syntax and the console owns the surface it is written on.
// Prec.highest, and it is not a precaution: added plainly it LOST to the
// theme's own rule and the editors came up wearing #1e1e2e, which is exactly
// the imported slab this override exists to prevent. Measured, not assumed.
export const editorSurface = Prec.highest(
  EditorView.theme({
    '&': { backgroundColor: 'transparent' },
    '.cm-gutters': { backgroundColor: 'transparent' },
    // The class the hand-rolled comment pass paints with (snippet.component):
    // shell and PromQL have no grammar here, and the flavour's own theme
    // cannot know about a class this console invented.
    '.cm-comment': { color: 'light-dark(#8c8fa1, #6e738d)', fontStyle: 'italic' },
    // The flavour paints the active line OPAQUE (surface0), and a line's
    // background sits above the selection layer: the line being selected in
    // is the active one, so a selection inside one line did not show at all.
    // A tint lets the selection through; the selection itself is the same
    // selector as the flavour's, or the flavour's more specific rule wins.
    '.cm-activeLine, .cm-activeLineGutter': {
      backgroundColor: 'color-mix(in srgb, var(--mat-sys-on-surface) 6%, transparent)',
    },
    '&.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground, .cm-selectionBackground, .cm-content ::selection': {
      backgroundColor: 'color-mix(in srgb, var(--mat-sys-primary) 35%, transparent)',
    },
  }),
);

// The three colours template-highlight.ts paints its verbs with, named rather
// than copied: peach, green and yellow of the same two flavours, Latte then
// Macchiato. CSS values, which is all they are used as.
export const FLAVOUR = {
  peach: 'light-dark(#fe640b, #f5a97f)',
  green: 'light-dark(#40a02b, #a6da95)',
  yellow: 'light-dark(#df8e1d, #eed49f)',
} as const;
