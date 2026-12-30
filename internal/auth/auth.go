// Package auth serves Meerkat's own authentication pages and endpoints. The
// pages are deliberately vanilla HTML (PAGE-01): light, framework-free, and
// meant to become integrator-customizable (theme, logo, layouts - PAGE-02/03).
package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"hash/crc32"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	netmail "net/mail"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/crypto/ssh"

	"github.com/softwarity/meerkat/internal/devtunnel"
	"github.com/softwarity/meerkat/internal/edition"
	"github.com/softwarity/meerkat/internal/evalmark"
	"github.com/softwarity/meerkat/internal/events"
	"github.com/softwarity/meerkat/internal/filters"
	"github.com/softwarity/meerkat/internal/fonts"
	"github.com/softwarity/meerkat/internal/mail"
	"github.com/softwarity/meerkat/internal/session"
	"github.com/softwarity/meerkat/internal/store"
)

// flowPage assembles a user-flow page (PAGE-01) from the shared chrome: ONE
// copy of the design tokens and layout for every page of the flow - the token
// block the theme editor rewrites at runtime (THEME-04) must exist exactly
// once. Titles and texts come from the request's locale (flowChrome.T);
// bodies differ, the chrome never does.
func flowPage(name, body string) *template.Template {
	page := strings.Replace(flowTop, "__TITLE__", "{{.Title}}", 1) + body + flowBottom
	return template.Must(template.New(name).Parse(page))
}

var (
	loginPage           = flowPage("login", loginBody)
	selectTenantPage    = flowPage("select-tenant", selectTenantBody)
	pluggedPage         = flowPage("plugged", pluggedBody)
	updatePasswordPage  = flowPage("update-password", updatePasswordBody)
	profilePage         = flowPage("profile", profileBody)
	profilePasswordPage = flowPage("profile-password", profilePasswordBody)
	profileSecurityPage = flowPage("profile-security", profileSecurityBody)
	profileDevPage      = flowPage("profile-dev", profileDevBody)
	profileDevKeyPage   = flowPage("profile-dev-key", profileDevKeyBody)
	specimenPage        = flowPage("specimen", specimenBody)
)

// previewLive is the listener the console's preview frames talk to - see the
// comment at its top. Spliced into flowBottom behind .Preview.
const previewLive = `    <script>
    // Live preview: the theme editor posts token values as the admin drags a
    // color - applied straight to :root, no reload. EVERY page the editor
    // previews carries it (the real flow pages never do - it sits behind
    // .Preview): a palette is judged on the page somebody stopped at, and a
    // listener on the specimen alone made every other page wait for a save.
    // Same-origin messages, --mk-* vars carrying light-dark(#hex, #hex)
    // values, nothing else passes.
    let hiTimer = null, hiVar = null, hiPrev = [], bgOn = false;
    function clearHighlight() {
      if (hiTimer) { clearInterval(hiTimer); hiTimer = null; }
      if (hiVar) {
        hiVar.forEach((k, i) => {
          if (hiPrev[i]) document.documentElement.style.setProperty(k, hiPrev[i]);
          else document.documentElement.style.removeProperty(k);
        });
        hiVar = null; hiPrev = [];
      }
    }
    addEventListener('message', (e) => {
      if (e.origin !== location.origin || !e.data || e.data.type !== 'meerkat-theme') return;
      if (e.data.vars && hiTimer) clearHighlight();
      for (const [k, v] of Object.entries(e.data.vars || {})) {
        // --mk-glow is the flat-design switch (1 = full effects, 0 = flat): a
        // bare 0|1, not a color - accept it explicitly, everything else must be
        // a --mk-* light-dark(#hex, #hex) pair.
        if (k === '--mk-glow' && /^[01]$/.test(v)) {
          document.documentElement.style.setProperty(k, v);
        } else if (/^--mk-[a-z-]+$/.test(k) && /^light-dark\((#[0-9a-f]{3,8}|black), (#[0-9a-f]{3,8}|black)\)$/i.test(v)) {
          document.documentElement.style.setProperty(k, v);
        }
      }
      if ('highlight' in e.data) {
        // Hovering a colour in the editor BLINKS what it drives here: the
        // tokens it makes visibly flip-flop - the clearest possible "this is
        // what changes". One token, or the several a source colour makes.
        // Hot pink on purpose: never part of a theme.
        clearHighlight();
        const asked = [].concat(e.data.highlight || []).filter((k) => /^--mk-[a-z-]+$/.test(k));
        if (asked.length) {
          hiVar = asked;
          hiPrev = asked.map((k) => document.documentElement.style.getPropertyValue(k));
          let on = false;
          const flash = () => {
            on = !on;
            asked.forEach((k, i) => {
              if (on) document.documentElement.style.setProperty(k, '#ff2d95');
              else if (hiPrev[i]) document.documentElement.style.setProperty(k, hiPrev[i]);
              else document.documentElement.style.removeProperty(k);
            });
          };
          flash();
          hiTimer = setInterval(flash, 400);
        }
      }
      // The background, live: the console holds the picked image as a data URI
      // long before it is saved, so the preview shows it from the drop. The
      // rule is rebuilt here from validated parts - the image must be a base64
      // image data URI, the fit one of three words, the dim a bounded number -
      // and it always exists so that clearing the image NEUTRALIZES the rule
      // the server rendered rather than falling back to it.
      if ('background' in e.data) {
        let st = document.getElementById('mk-bg');
        if (!st) { st = document.createElement('style'); st.id = 'mk-bg'; document.head.append(st); }
        const bg = e.data.background || {};
        const isImg = (v) => typeof v === 'string' &&
          /^data:image\/(png|jpeg|webp|svg\+xml);base64,[a-zA-Z0-9+/=]+$/.test(v);
        // One scheme's background-* declarations, or "none" when it has no image.
        const layer = (img, fit, dim) => {
          if (!isImg(img)) return 'background-image: none;';
          const size = fit === 'contain' ? 'contain' : (fit === 'tile' ? 'auto' : 'cover');
          const repeat = fit === 'tile' ? 'repeat' : 'no-repeat';
          const d = Math.max(0, Math.min(100, Number(dim) || 0));
          const over = d
            ? 'linear-gradient(color-mix(in srgb, var(--mk-surface) ' + d + '%, transparent),' +
              'color-mix(in srgb, var(--mk-surface) ' + d + '%, transparent)), '
            : '';
          return 'background-image: ' + over + 'url("' + img + '"); background-size: ' + size +
            '; background-repeat: ' + repeat + ';';
        };
        const darkImg = bg.both ? bg.image : bg.imageDark;
        bgOn = isImg(bg.image) || isImg(darkImg);
        if (!bgOn) {
          st.textContent = 'body::before { content: none; }';
        } else {
          const common = "content: ''; position: fixed; inset: 0; z-index: 0; pointer-events: none; background-position: center;";
          const light = layer(bg.image, bg.fit, bg.dim);
          const dark = bg.both ? light : layer(bg.imageDark, bg.fitDark, bg.dimDark);
          // Same picture for both schemes: one rule. Otherwise the scheme picks
          // the image - the preview panes carry a mk-scheme class, so the class
          // rules below select; a served auto page falls to the media query.
          let css = 'body::before { ' + common + ' ' + light + ' }';
          if (dark !== light) {
            css += '@media (prefers-color-scheme: dark) { body::before { ' + dark + ' } }' +
              'body.mk-scheme-dark::before { ' + dark + ' }' +
              'body.mk-scheme-light::before { ' + light + ' }';
          }
          st.textContent = css;
        }
      }
      // The arrangement, live: this page carries every layout's CSS, so
      // switching one is switching a class. The names are checked against the
      // catalogue the server wrote into the page - nothing else becomes a
      // class here.
      // The typefaces, live, by NAME: the stacks are the server's, written
      // into the page, so nothing from a message reaches a font-family but a
      // family this gateway ships. An empty slot is the system's again.
      if (e.data.fonts) {
        const stacks = {{.FontStacks}};
        const root = document.documentElement.style;
        const f = e.data.fonts;
        const set = (v, name, none) => {
          if (typeof name !== 'string') return;
          if (name && stacks[name]) root.setProperty(v, stacks[name]);
          else if (!name) { if (none) root.setProperty(v, none); else root.removeProperty(v); }
        };
        set('--mk-display', f.display, '');
        set('--mk-font', f.body, stacks['']);
        set('--mk-mono', f.code, stacks['mono:']);
      }
      if ('layout' in e.data) {
        const lay = e.data.layout || {};
        const names = {{.LayoutNames}};
        if (names.includes(lay.name)) {
          for (const n of names) document.body.classList.remove('mk-' + n);
          document.body.classList.add('mk-' + lay.name);
          document.body.classList.toggle('side-right', lay.side === 'right');
        }
      }
      const brand = e.data.brand;
      if (brand) {
        const w = document.querySelector('.wordmark');
        if (w && typeof brand.name === 'string') w.textContent = brand.name || 'MEERKAT';
        const tl = document.querySelector('.tagline');
        if (tl && typeof brand.tagline === 'string') tl.textContent = brand.tagline;
        const mark = document.querySelector('.mark');
        const svg = mark && mark.querySelector('svg');
        let img = mark && mark.querySelector('img.applogo');
        const okLogo = typeof brand.logo === 'string' &&
          /^data:image\/(png|jpeg|webp|svg\+xml);base64,[a-zA-Z0-9+/=]+$/.test(brand.logo);
        if (mark && okLogo) {
          if (!img) { img = document.createElement('img'); img.className = 'applogo'; mark.prepend(img); }
          // The size travels as a class, and only the two known ones do: an
          // arbitrary string from a message is not a class name here.
          const big = brand.logoSize === 'large' || brand.logoSize === 'xlarge';
          img.className = big ? 'applogo ' + brand.logoSize : 'applogo';
          img.src = brand.logo; img.style.display = '';
          if (svg) svg.style.display = 'none';
        } else {
          if (img) img.style.display = 'none';
          // No logo: the dashed placeholder asks for one, unless a background
          // already answers the question of whose application this is.
          if (svg) svg.style.display = bgOn ? 'none' : '';
        }
      }
    });
    </script>
`

// specimenBody is the REAL login screen with its error state made visible -
// one honest screen, and together its elements already exercise every theme
// token (fields, card, CTA, texts, outline, error, glow).
const specimenBody = `    <form onsubmit="return false">
      <p class="error" role="alert">Access refused: outside your working hours.</p>
      <label class="field">
        <span>Username</span>
        <input value="alice" readonly>
      </label>
      <label class="field">
        <span>Password</span>
        <input type="password" value="secret-secret" readonly>
      </label>
      <button type="button">Sign in</button>
    </form>
`

const flowTop = `<!doctype html>
<html lang="{{.Lang}}" dir="{{.Dir}}"{{if .Timezone}} data-tz="{{.Timezone}}"{{end}}>
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <link rel="icon" href="/meerkat/favicon">
  <title>__TITLE__</title>
  <style>
    {{.ThemeCSS}}
    {{.Brand.BackgroundCSS}}
    {{if ne .Scheme "auto"}}:root { color-scheme: {{.Scheme}}; }{{end}}
    * { box-sizing: border-box; }
    body {
      font-family: var(--mk-font); min-height: 100vh; margin: 0;
      display: grid; place-items: center; color: var(--mk-on-surface);
      overflow-x: hidden; position: relative;
      /* room at the foot for the mark, which is placed there */
      padding: 32px 16px 52px;
      background:
        radial-gradient(1000px 720px at 80% -12%, color-mix(in srgb, var(--mk-night) calc(62% * var(--mk-glow, 1)), transparent), transparent 62%),
        radial-gradient(760px 460px at 50% 120%, color-mix(in srgb, var(--mk-tertiary) calc(18% * var(--mk-glow, 1)), transparent), transparent 60%),
        var(--mk-surface);
    }
    /* desert-dusk grain over the whole field */
    body::after {
      content: ''; position: fixed; inset: 0; pointer-events: none; z-index: 2; opacity: .04;
      background-image: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='140' height='140'%3E%3Cfilter id='n'%3E%3CfeTurbulence type='fractalNoise' baseFrequency='0.8' numOctaves='2' stitchTiles='stitch'/%3E%3C/filter%3E%3Crect width='100%25' height='100%25' filter='url(%23n)'/%3E%3C/svg%3E");
    }
    .watch {
      position: relative; z-index: 3; width: min(360px, 90vw);
      display: grid; justify-items: center; text-align: center;
    }
    /* The mark, at the foot of every page this product serves - in the SHARED
       chrome, where the markup that needs it lives. It spent a version inside
       one page's style block, so everywhere else it rendered as a browser's
       default blue link over a photograph, which is as good as not rendering
       at all. Removing it is what the white-label licence buys. */
    .powered {
      position: absolute; left: 0; right: 0; bottom: 14px;
      margin: 0; text-align: center; z-index: 3;
    }
    .powered a {
      font-family: var(--mk-mono); font-size: .58rem; letter-spacing: .18em;
      text-transform: uppercase; text-decoration: none;
      color: var(--mk-on-surface-variant);
      text-shadow: 0 1px 3px var(--mk-surface), 0 0 8px var(--mk-surface);
    }
    .powered a:hover { color: var(--mk-primary); }
    /* The name of this request (OBS-04): readable enough to copy, quiet
       enough that nobody reads it who is not looking for it. Under the mark
       when there is one, in its place when there is not - selectable, because
       the whole point is that somebody hands it to support. */
    .trace-id {
      position: absolute; left: 0; right: 0; bottom: 3px;
      margin: 0; text-align: center; z-index: 3;
      font-family: var(--mk-mono); font-size: .52rem; letter-spacing: .06em;
      color: var(--mk-on-surface-variant); opacity: .45;
      user-select: all;
    }
    /* The way back, on eighteen pages - and styled on one of them, which is
       why the sign-in page offered "Forgot your password?" as a browser's
       default blue underline over somebody's branding photograph. A rule
       written next to the markup it dresses is a rule every page gets. */
    /* Why a page refused, above the choice it offers. Not an error - nothing
       went wrong - so it wears the muted note, not the red one. */
    /* Why the chooser reappeared. A WARNING, not an error: nothing broke, the
       page asked for an organisation this session is not in. So it is made to
       be read - a marked callout rather than grey small print under a list -
       without the red of a failure. The bar takes the accent so it stays
       coherent whatever preset is active; no theme carries a warning colour. */
    .why {
      margin: 0 0 2px; padding: 9px 12px; text-align: start; font-size: .82rem;
      color: var(--mk-on-tertiary-container);
      background: var(--mk-tertiary-container);
      border-inline-start: 3px solid var(--mk-tertiary);
      border-radius: var(--mk-radius-small);
    }
    /* The way OUT of a step. The organisation chooser and the group chooser
       are the two pages with no exit: somebody who signed in as the wrong
       person, or into an account that reaches nothing, had a cookie to clear
       by hand and nothing else. Styled as the way back rather than as an
       action, because leaving is not what the page is for. In the SHARED
       chrome, since both pages need it - the lesson the mark and the back
       link each paid for once. */
    /* The way OUT at the foot of a flow page - six pages offer it - is a
       button and nothing else. It was wearing THE CARD: surface, border, the
       hairline accent along the top and twenty-six pixels of padding, because
       the rule above grants all of that to any form element and .leave only
       reset the button inside it. So a text link sat in a panel of its own,
       taller than the choice it followed. */
    form.leave {
      margin: 10px 0 0; padding: 0; width: auto; text-align: center;
      display: block; background: none; border: 0; box-shadow: none;
      backdrop-filter: none; animation: none;
    }
    form.leave::before { display: none; }
    form.leave button {
      margin: 0; padding: 0; width: auto; font-size: .8rem; font-weight: 400;
      font-family: inherit; background: none; color: var(--mk-on-surface-variant);
      box-shadow: none;
    }
    form.leave button:hover {
      color: var(--mk-secondary); text-decoration: underline;
      filter: none; box-shadow: none; transform: none;
    }
    /* The unavailable page (LIFE-05). Its statement is the whole page, so it
       carries the weight - a lead sized as a caption under a message sized as
       a paragraph put the operator's sentence above the announcement, which
       is the wrong way round on the one page a visitor reads to learn one
       thing. The message is what it is: their own words, subordinate, and
       measured so a long one does not run the width of a layout. */
    /* Centred EXPLICITLY, like every other centred thing in this chrome. The
       card is start-aligned in the layouts built around a form - split and
       drawer say so outright - so nothing here inherits a centre, and every
       block that wants one asks for it. Leaning on inheritance is what left a
       heading and a message hanging on the left of a page whose dot, footnote,
       link and controls were all centred. */
    .maint-lead {
      margin: 0; text-align: center;
      font-family: var(--mk-display, var(--mk-mono)); font-size: .95rem; font-weight: 600;
      letter-spacing: .14em; text-transform: uppercase; color: var(--mk-primary);
    }
    .maint-when {
      margin: 8px auto 0; max-width: 44ch; text-align: center;
      font-size: .82rem; color: var(--mk-on-surface-variant);
    }
    .maint-msg {
      margin: 14px auto 0; max-width: 44ch; text-align: center;
      font-size: .9rem; line-height: 1.55; color: var(--mk-on-surface-variant);
    }
    /* The one thing worth keeping from the page this replaced: something that
       moves. An outage page with nothing alive on it reads as a page that is
       itself broken. */
    .maint-dot {
      width: 8px; height: 8px; margin: 26px auto 0; border-radius: 50%;
      background: var(--mk-tertiary); animation: maint-pulse 2.4s ease-in-out infinite;
    }
    @keyframes maint-pulse {
      0%, 100% { opacity: .35; box-shadow: 0 0 0 0 transparent; }
      50% { opacity: 1; box-shadow: 0 0 14px 2px var(--mk-tertiary); }
    }
    @media (prefers-reduced-motion: reduce) { .maint-dot { animation: none; opacity: .8; } }
    /* The footnote, only ever shown to whoever administers here. pre-line,
       because the catalogue carries the break: a sentence about them and a
       sentence about everybody else are two lines, and a translator should not
       have to know any markup to keep them so. */
    .maint-note {
      margin: 30px 0 0; text-align: center; font-size: .8rem; line-height: 1.5;
      white-space: pre-line; color: var(--mk-on-surface-variant);
    }
    .maint-go { margin: 8px 0 0; text-align: center; font-size: .8rem; }
    .maint-go a { color: var(--mk-primary); }
    .back { margin: 6px 0 0; text-align: center; font-size: .8rem; }
    .back a { color: var(--mk-primary); text-decoration: none; }
    .back a:hover { text-decoration: underline; }
    /* A sign-in form is narrow on purpose - it is two fields. A LIST is not:
       at 360px a browser name is three letters and an ellipsis, and the page
       spends its width on the photograph behind it. */
    body.list .watch { width: min(520px, 94vw); }
    /* The account's pages are wider still, and all the same width: room for
       two columns, which is what keeps a profile from being one tall strip.
       Written BEFORE the arrangement, which wins the ties: an arrangement
       that sizes its own column (split, drawer, banner) says how it widens. */
    body.wide .watch { width: min(780px, 94vw); }
    body.wide .pane { width: 100%; }
    /* Two columns when the card has the room, one under the other when it
       has not: the columns WRAP, because the card's width is the
       arrangement's to decide and only the content knows what it got. */
    .cols { display: flex; flex-wrap: wrap; gap: 22px 36px; align-items: flex-start; }
    .cols > * { flex: 1 1 260px; min-width: 0; }
    /* the sentinel, with the alarm signal radiating behind it */
    .mark {
      position: relative; margin-bottom: 24px;
      display: grid; place-items: center;
      animation: rise .7s both;
    }
    .meerkat {
      position: relative; z-index: 1; width: 56px; height: auto;
      --meerkat-eye: light-dark(#2E2C2A, #F0E2CB);
      filter: drop-shadow(0 0 calc(14px * var(--mk-glow, 1)) color-mix(in srgb, var(--mk-primary-container) calc(70% * var(--mk-glow, 1)), transparent));
    }
    /* The BOX the logo is drawn in, square and object-fit: contain, so any
       picture arrives whole. Its side is the branding's choice (LogoSize),
       carried as a class - a wide wordmark laid in the 56px box comes out
       14px tall, which is the one thing a logo must never be. A layout that
       needs its own size still wins: it names the element under a body class,
       which outranks these two. */
    .applogo {
      position: relative; z-index: 1; object-fit: contain;
      width: var(--mk-logo, 56px); height: var(--mk-logo, 56px);
      filter: drop-shadow(0 0 calc(14px * var(--mk-glow, 1)) color-mix(in srgb, var(--mk-primary-container) calc(60% * var(--mk-glow, 1)), transparent));
    }
    .applogo.large { --mk-logo: 88px; }
    .applogo.xlarge { --mk-logo: 128px; }
    .generic {
      position: relative; z-index: 1; width: 52px; height: 52px;
      color: var(--mk-primary); opacity: .9;
    }
    .mark.pulse::before, .mark.pulse::after {
      content: ''; position: absolute; top: 62%; left: 50%; width: 16px; height: 16px;
      transform: translate(-50%, -50%); border-radius: 50%;
      border: 1px solid var(--mk-primary); opacity: 0;
      animation: ping 2.8s ease-out infinite;
    }
    .mark.pulse::after { animation-delay: 1.4s; }
    /* The titles are set in the theme's DISPLAY face when it has one (the
       builder's display font), each in the face it always had otherwise. */
    .wordmark {
      font-family: var(--mk-display, inherit);
      margin: 0; font-weight: 800; font-size: 2.6rem; line-height: 1;
      letter-spacing: .34em; text-indent: .34em;
      background: linear-gradient(180deg, var(--mk-on-surface), color-mix(in srgb, var(--mk-primary) calc(100% * var(--mk-glow, 1)), var(--mk-on-surface)));
      -webkit-background-clip: text; background-clip: text; color: transparent;
      animation: rise .7s .08s both;
    }
    /* The edition beside the console's wordmark: a badge, not a letter of it -
       its own colour, since the wordmark paints its text with a gradient. */
    .wordmark .edition {
      display: inline-block; vertical-align: top; margin-left: -.1em;
      padding: 3px 7px; border: 1px solid var(--mk-tertiary); border-radius: 999px;
      font-family: var(--mk-mono); font-size: .26em; font-weight: 700;
      letter-spacing: .1em; text-indent: 0; line-height: 1;
      color: var(--mk-tertiary); -webkit-text-fill-color: var(--mk-tertiary);
    }
    .tagline {
      margin: 8px 0 24px; font-family: var(--mk-mono); font-size: .68rem;
      letter-spacing: .22em; text-transform: uppercase; color: var(--mk-on-surface-variant);
      animation: rise .7s .16s both;
    }
    /* THE card. A form gets it for nothing, because most flow pages are one
       form - but a list of passkeys, a set of facts and a page of authorities
       are cards too, and they used to sit straight on the background image,
       where a branded photograph decides whether the text can be read. Any
       block may now ask for it. */
    form, .panel {
      margin-top: 10px; width: 100%; text-align: start;
      display: grid; gap: 16px; padding: 26px 24px 24px;
      background: color-mix(in srgb, var(--mk-surface-container) calc(82% + 18% * (1 - var(--mk-glow, 1))), transparent);
      border: 1px solid var(--mk-outline); border-radius: var(--mk-radius);
      backdrop-filter: blur(calc(6px * var(--mk-glow, 1))); position: relative;
      animation: rise .7s .24s both;
    }
    /* The hairline along the top edge of the card, in the primary
       CONTAINER: with Color match that is the source colour itself, the one
       the integrator typed, which no other role carries untouched. */
    form::before, .panel::before {
      content: ''; position: absolute; inset: 0 0 auto 0; height: 2px;
      border-radius: var(--mk-radius) var(--mk-radius) 0 0;
      background: linear-gradient(90deg, transparent, var(--mk-primary-container), transparent);
      opacity: calc(.95 * var(--mk-glow, 1));
    }
    /* A form INSIDE a card is not a card of its own - the card around it
       already carries the surface, the border and the padding. Written once,
       here, because every page that puts a form in a panel had started
       stripping it by hand, each in its own words. */
    .panel form {
      margin: 0; padding: 0; width: 100%;
      background: none; border: 0; box-shadow: none; backdrop-filter: none;
      animation: none;
    }
    .panel form::before { display: none; }
    /* except in a row, where a form is one button among the columns */
    .panel > .rows .row form { width: auto; display: inline-grid; }
    /* A card's own heading: the same small caps the sections use, inside. */
    .panel > h2 {
      margin: 0; font-family: var(--mk-display, inherit); font-size: 1.2rem; line-height: 1.3;
      color: var(--mk-primary); font-weight: 600;
    }
    .panel > .panel-hint {
      margin: -8px 0 0; font-size: .76rem; color: var(--mk-on-surface-variant);
    }
    /* Lists inside a card: rows separated by a hairline, gaps handled here so
       a page never re-invents them. */
    .panel > .rows {
      display: grid; overflow-y: auto; max-height: 60vh;
      /* out to the card's inner edge, so the scrollbar rides the border
         instead of hovering short of it */
      margin-inline: -24px;
    }
    .panel > .rows > .row {
      display: flex; align-items: center; gap: 12px; padding: 11px 24px;
    }
    .panel > .rows > .row + .row { border-top: 1px solid color-mix(in srgb, var(--mk-outline) 45%, transparent); }
    .panel > .rows::-webkit-scrollbar { width: 10px; }
    .panel > .rows::-webkit-scrollbar-thumb {
      border-radius: 999px; background: color-mix(in srgb, var(--mk-on-surface-variant) 35%, transparent);
    }
    .panel > .rows::-webkit-scrollbar-track { background: none; }
    .field { display: grid; gap: 7px; }
    /* show/hide toggle injected into every password input */
    .pw-wrap { position: relative; display: grid; }
    .pw-wrap input { width: 100%; padding-inline-end: 42px; }
    .pw-toggle {
      position: absolute; right: 6px; top: 50%; transform: translateY(-50%);
      margin: 0; padding: 6px; border: 0; background: none; box-shadow: none;
      color: var(--mk-on-surface-variant); cursor: pointer; line-height: 0;
    }
    .pw-toggle:hover { color: var(--mk-secondary); filter: none; box-shadow: none; transform: translateY(-50%); }
    .pw-toggle svg { display: block; }
    /* A copy button injected into every [data-copy] block - a command, a
       setup key, backup codes: things somebody takes elsewhere, one place. It
       sits in the block's top corner, outside what scrolls. */
    .cp-wrap { position: relative; display: grid; }
    .cp-wrap > [data-copy] { padding-inline-end: 42px; }
    .cp-btn {
      position: absolute; top: 5px; right: 5px; margin: 0; width: 28px; height: 28px; padding: 0;
      border: 1px solid transparent; border-radius: var(--mk-radius-small);
      background: var(--mk-surface-container-high);
      color: var(--mk-on-surface-variant); cursor: pointer; display: grid; place-items: center; box-shadow: none;
    }
    .cp-btn:hover { color: var(--mk-secondary); border-color: var(--mk-outline); filter: none; box-shadow: none; transform: none; }
    .cp-btn:active { transform: none; }
    .cp-btn.ok { color: var(--mk-tertiary); border-color: var(--mk-tertiary); }
    .field > span {
      font-family: var(--mk-mono); font-size: .64rem; letter-spacing: .18em;
      text-transform: uppercase; color: var(--mk-on-surface-variant);
    }
    input {
      padding: 11px 13px; border-radius: var(--mk-radius-small);
      border: 1px solid var(--mk-outline); background: var(--mk-surface-container-high);
      color: inherit; font-size: 1rem; font-family: var(--mk-mono);
      transition: border-color .15s, box-shadow .15s;
    }
    input:focus {
      outline: none; border-color: var(--mk-primary);
      box-shadow: 0 0 0 3px color-mix(in srgb, var(--mk-primary) 22%, transparent);
    }
    /* A browser fills a remembered field with a background of its own, and
       background-color cannot override it: the browser applies it internally,
       above any author rule. An INSET box-shadow can, because it paints over
       that background instead of replacing it. Without this, a dark theme gets
       Chrome's pale yellow blended into it, which reads as an olive slab.
       :autofill is the standard name, :-webkit-autofill what most engines still
       answer to, so both are given. The focus ring is repeated in the focused
       case or this more specific rule would drop it. */
    input:-webkit-autofill,
    input:-webkit-autofill:hover,
    input:autofill {
      -webkit-text-fill-color: var(--mk-on-surface);
      -webkit-box-shadow: 0 0 0 1000px var(--mk-surface-container-high) inset;
      box-shadow: 0 0 0 1000px var(--mk-surface-container-high) inset;
      caret-color: var(--mk-on-surface);
    }
    input:-webkit-autofill:focus,
    input:autofill:focus {
      -webkit-box-shadow: 0 0 0 3px color-mix(in srgb, var(--mk-primary) 22%, transparent),
                          0 0 0 1000px var(--mk-surface-container-high) inset;
      box-shadow: 0 0 0 3px color-mix(in srgb, var(--mk-primary) 22%, transparent),
                  0 0 0 1000px var(--mk-surface-container-high) inset;
    }
    button {
      margin-top: 4px; padding: 12px; border: 0; border-radius: var(--mk-radius-small);
      background: var(--mk-primary); color: var(--mk-on-primary);
      font-family: inherit; font-size: .95rem; font-weight: 700; letter-spacing: .02em; cursor: pointer;
      box-shadow: 0 8px calc(24px * var(--mk-glow, 1)) color-mix(in srgb, var(--mk-primary) calc(26% * var(--mk-glow, 1)), transparent);
      transition: transform .12s, box-shadow .2s, filter .2s;
    }
    button:hover { filter: brightness(1.06); box-shadow: 0 10px calc(30px * var(--mk-glow, 1)) color-mix(in srgb, var(--mk-primary) calc(40% * var(--mk-glow, 1)), transparent); }
    button:active { transform: translateY(1px); }
    /* The page's one action when it is a LINK (go and sign in, once a
       password is reset or an account confirmed): the same filled button. A
       pale tonal one there read as switched off, on a page with nothing else
       to do. */
    a.primary {
      display: block; margin-top: 4px; padding: 12px; border-radius: var(--mk-radius-small);
      background: var(--mk-primary); color: var(--mk-on-primary); text-align: center; text-decoration: none;
      font-size: .95rem; font-weight: 700; letter-spacing: .02em;
      box-shadow: 0 8px calc(24px * var(--mk-glow, 1)) color-mix(in srgb, var(--mk-primary) calc(26% * var(--mk-glow, 1)), transparent);
    }
    a.primary:hover { filter: brightness(1.06); }
    .error {
      margin: 0; padding: 9px 12px; border-radius: var(--mk-radius-small);
      color: var(--mk-error); font-size: .82rem;
      /* Newlines kept: a preview shows every refusal a page can give at once,
         one per line, and a served page that wraps its message over two lines
         gets two lines rather than one run-on sentence. */
      white-space: pre-line;
      background: color-mix(in srgb, var(--mk-error) 12%, transparent);
      border: 1px solid color-mix(in srgb, var(--mk-error) 30%, transparent);
    }
    /* The password checklist (AUTH-10): what the policy asks for, ticked as
       someone types. Shown from the first keystroke and not before - an
       untouched field covered in red crosses reads as a form already failed. */
    .pw-rules { margin: -4px 0 2px; padding: 0; list-style: none; font-size: .76rem; }
    .pw-rules > li:first-child {
      color: var(--mk-on-surface-variant); margin-bottom: 3px;
    }
    .pw-rules > li.rule {
      display: flex; align-items: center; gap: 7px;
      color: var(--mk-on-surface-variant); padding: 1px 0;
    }
    .pw-rules > li.rule::before {
      content: ""; width: 13px; height: 13px; flex: none; border-radius: 50%;
      border: 1.5px solid currentColor; opacity: .45;
      transition: opacity .15s, background-color .15s;
    }
    .pw-rules.typed > li.rule.met { color: var(--mk-tertiary); }
    .pw-rules.typed > li.rule.met::before {
      opacity: 1; border-color: var(--mk-tertiary); background: var(--mk-tertiary);
    }
    .foot {
      margin: 22px 0 0; font-family: var(--mk-mono); font-size: .64rem;
      letter-spacing: .2em; text-transform: uppercase; color: var(--mk-on-surface-variant);
      display: inline-flex; align-items: center; gap: 8px;
      animation: rise .7s .32s both;
    }
    .foot::before {
      content: ''; width: 6px; height: 6px; border-radius: 50%;
      background: var(--mk-tertiary); box-shadow: 0 0 calc(8px * var(--mk-glow, 1)) var(--mk-tertiary);
    }
    /* tenant selection (TENANT-03) */
    /* A page's title, and a card's: in the primary, as Material Theme
       Builder sets its headings - the one place where the theme's own colour
       is read as type rather than as a surface. */
    /* A real heading, the largest words of the card: what the page asks is
       read first. It was the SMALLEST text on the screen, in spaced capitals
       a German title outgrew and an Arabic one could not join. The theme's
       display face and primary colour stay its signature. */
    .lead {
      margin: 0; font-family: var(--mk-display, inherit); font-size: 1.2rem; font-weight: 600;
      line-height: 1.3; letter-spacing: 0; text-transform: none; color: var(--mk-primary);
      overflow-wrap: anywhere;
    }
    /* A card's explanation under its title, for every page: each page used to
       write its own, and one that forgot drew it as body text, as loud as the
       title. A page's own rule still wins. */
    .hint { margin: 0; font-size: .86rem; line-height: 1.5; color: var(--mk-on-surface-variant); }
    /* Where a mail went, said back: the one thing to check when none arrives. */
    .sent-to { margin: 0; font-size: .9rem; color: var(--mk-on-surface); overflow-wrap: anywhere; }
    /* "Nothing received?" under a card that waits for a mail: the sentence,
       then the way to ask again, as a link-weight button. */
    form.leave.resend { display: grid; gap: 4px; justify-items: center; margin-top: 14px; }
    form.leave.resend .hint { font-size: .8rem; text-align: center; }
    form.leave.resend button { color: var(--mk-primary); font-size: .86rem; }
    /* The small spaced capitals stay for what is a LABEL over a group, never a
       sentence: "or continue without signing in" over the public links. */
    .eyebrow {
      margin: 0; font-family: var(--mk-display, var(--mk-mono)); font-size: .68rem;
      letter-spacing: .18em; text-transform: uppercase; color: var(--mk-primary);
    }
    /* A warning sentence inside a card: read as a warning, not as a title. */
    .warn-line {
      margin: 0; padding: 10px 12px; border-radius: var(--mk-radius-small, 8px);
      font-size: .9rem; line-height: 1.45; color: var(--mk-on-surface);
      background: color-mix(in srgb, var(--mk-error) 8%, transparent);
      border: 1px solid color-mix(in srgb, var(--mk-error) 35%, transparent);
    }
    /* Scripts whose letters join or stack (Arabic, Devanagari, Thai) break
       under letter-spacing: every spaced label goes back to normal there. */
    html:lang(ar) *, html:lang(hi) *, html:lang(th) * { letter-spacing: normal !important; }
    /* An ALTERNATIVE action - another authority, a passkey, an organisation
       to pick, a second way to get a code: Material 3's filled tonal button,
       on the secondary container. The one filled primary button stays the
       page's main action; these sit beside it without competing. */
    /* The palette's own pair, never a mix: a theme's on-container and the
       page's text colour need not lean the same way (a dark word on a mid
       fill in one scheme), and a mix of the two read as no colour at all.
       The weight is what keeps the words from looking switched off. */
    button.choice, a.choice {
      margin: 0; padding: 13px 16px; display: flex; align-items: center; gap: 12px;
      background: var(--mk-secondary-container); color: var(--mk-on-secondary-container);
      border: 1px solid transparent; box-shadow: none; font-weight: 500;
      transition: border-color .15s, transform .12s;
    }
    button.choice:hover, a.choice:hover {
      border-color: var(--mk-secondary); filter: none; box-shadow: none;
      background: color-mix(in srgb, var(--mk-on-secondary-container) 8%, var(--mk-secondary-container));
    }
    button.choice .choice-type, a.choice .choice-type { color: inherit; opacity: .75; }
    /* An organisation whose hours are closed for this person: shown, not
       offered (TENANT-04). */
    button.choice:disabled { opacity: .55; cursor: not-allowed; transform: none; }
    button.choice:disabled:hover { border-color: transparent; background: var(--mk-secondary-container); }
    /* The one already in use: not offered either, but it is not refused - it
       is where the person stands. Full strength, an outline and a word. */
    button.choice.current:disabled { opacity: 1; cursor: default; border-color: var(--mk-primary); }
    button.choice.current:disabled:hover { border-color: var(--mk-primary); }
    a.choice { justify-content: center; text-decoration: none; border-radius: 10px; }
    /* Two authorities in a row are two buttons: on a filled ground, with no
       outline left to tell them apart, they need the gap the grid of a card
       gives everything else. */
    a.choice + a.choice { margin-top: 8px; }
    /* Connecting an agent (MCP-07): the page where somebody decides what an
       agent may do. Written HERE and not in the page's own body, for the
       reason the two comments above already paid for once. */
    .consent { gap: 18px; }
    .consent h1 { color: var(--mk-primary); font-family: var(--mk-display, inherit); }
    .consent fieldset {
      margin: 0; padding: 0; border: 0; width: 100%;
      display: grid; gap: 8px;
    }
    .consent legend {
      padding: 0 0 8px; font-family: var(--mk-mono); font-size: .68rem;
      letter-spacing: .18em; text-transform: uppercase; color: var(--mk-on-surface-variant);
    }
    label.choice {
      display: flex; align-items: flex-start; gap: 12px; text-align: start;
      padding: 12px 14px; cursor: pointer;
      background: var(--mk-surface-container-high); color: var(--mk-on-surface);
      border: 1px solid var(--mk-outline); border-radius: 10px;
      transition: border-color .15s;
    }
    label.choice:hover { border-color: var(--mk-secondary); }
    label.choice:has(input:checked) {
      border-color: var(--mk-secondary);
      background: var(--mk-secondary-container); color: var(--mk-on-secondary-container);
    }
    label.choice input { margin-top: 3px; accent-color: var(--mk-secondary); }
    label.choice small { display: block; margin-top: 3px; color: var(--mk-on-surface-variant); }
    label.choice:has(input:checked) small { color: var(--mk-on-secondary-container); opacity: .8; }
    .consent .actions { display: flex; gap: 10px; width: 100%; }
    .consent .actions button { flex: 1; margin: 0; }
    button.ghost {
      background: transparent; color: var(--mk-on-surface-variant);
      border: 1px solid var(--mk-outline); box-shadow: none;
    }
    button.ghost:hover { filter: none; box-shadow: none; border-color: var(--mk-outline); color: var(--mk-on-surface); }
    .consent .note { margin: 0; font-size: .78rem; color: var(--mk-on-surface-variant); }
    /* "or sign in with", set apart from the form above it */
    .sep {
      margin: 18px 0 10px; text-align: center; font-size: .85rem;
      color: var(--mk-on-surface-variant);
    }
    .choice-name { flex: 1; text-align: start; }
    /* What a choice is, or why it is closed: words to read, at body size. */
    .choice-type {
      font-size: .78rem; color: var(--mk-on-surface-variant);
    }
    /* public routes reachable without signing in, offered under the form */
    .public { margin-top: 20px; animation: rise .7s .36s both; }
    .public-links {
      display: flex; flex-wrap: wrap; gap: 8px; justify-content: center; margin-top: 10px;
    }
    .public-links a {
      padding: 6px 14px; border-radius: 999px; border: 1px solid var(--mk-outline);
      color: var(--mk-on-surface); text-decoration: none; font-size: .82rem;
      background: var(--mk-surface-container);
    }
    .public-links a:hover { border-color: var(--mk-secondary); }
    /* A container of the catalogue: its label on a line of its own, over its
       modules. Empty, it is the line break back to the top level. */
    .public-links .group {
      flex-basis: 100%; margin-top: 6px;
      font-family: var(--mk-mono); font-size: .62rem; letter-spacing: .14em; text-transform: uppercase;
      color: var(--mk-on-surface-variant);
    }
    .public-links .group:first-child { margin-top: 0; }
    .public-links .group:empty { margin-top: 0; }
    /* button.pk-btn: must out-rank button.choice, whose margin: 0 wins over
       a bare class selector */
    button.pk-btn { margin-top: 0; width: 100%; justify-content: center; }
    /* The other ways in: one column of alike buttons under the form. */
    .alts { display: grid; gap: 8px; width: 100%; margin-top: 18px; }
    .alts .sep { margin: 0 0 2px; }
    .alts > a.choice + a.choice { margin-top: 0; }
    /* language / color-scheme switchers - persisted in cookies, applied
       server-side on the next render (no flash) */
    /* Centred like everything else in the card. It is the one thing here that
       did not follow: .watch centres its children and the text inherits it,
       but a flex row ignores text-align, so the language and scheme controls
       sat at the pane's left edge while the page above them was centred - a
       few pixels off on a narrow card, and half a screen off on a wide
       layout. It is a footer of the page, so it is centred on the page, and
       there is one behaviour rather than one per page. */
    .prefs {
      margin-top: 18px; display: flex; align-items: center; justify-content: center;
      gap: 4px; animation: rise .7s .4s both;
    }
    .prefs button {
      margin: 0; padding: 4px 9px; font-family: var(--mk-mono); font-size: .62rem;
      letter-spacing: .12em; text-transform: uppercase; font-weight: 600;
      background: transparent; color: var(--mk-on-surface-variant);
      border: 1px solid transparent; border-radius: 999px; box-shadow: none; cursor: pointer;
    }
    .prefs button:hover { border-color: var(--mk-outline); filter: none; box-shadow: none; transform: none; }
    .prefs button.on { color: var(--mk-on-secondary-container); border-color: transparent; background: var(--mk-secondary-container); }
    .prefs .sep { width: 1px; height: 14px; background: var(--mk-outline); margin: 0 5px; }
    /* language icon-menu + the single 3-state scheme button */
    .langbox { position: relative; display: inline-flex; }
    .lang-toggle svg { display: block; }
    /* The scheme button holds one icon, not a word: a square box with the glyph
       centred, so the three states are the same shape whatever they draw. */
    .prefs button.scheme-cycle { display: inline-flex; align-items: center; justify-content: center;
      width: 28px; height: 28px; padding: 0; }
    .scheme-cycle svg { display: block; width: 17px; height: 17px; }
    /* Twenty-two languages is a tall menu, and it opens UPWARDS from a control at
       the foot of the page: on a short window it ran off the top and the first
       half of the alphabet was unreachable. It is bounded and it scrolls -
       never taller than the window minus a margin - and the script below
       lowers its anchor when even that would not fit, because a menu detached
       from its button beats a menu with its head off the screen. */
    .lang-menu {
      position: absolute; bottom: calc(100% + 8px); left: 50%; transform: translateX(-50%);
      display: grid; gap: 2px; min-width: 150px; padding: 6px;
      max-height: calc(100vh - 24px); overflow-y: auto; overscroll-behavior: contain;
      background: var(--mk-surface-container); border: 1px solid var(--mk-outline);
      border-radius: var(--mk-radius-small); z-index: 5;
      box-shadow: 0 8px 24px rgb(0 0 0 / .25);
    }
    .lang-menu button {
      font-family: inherit; letter-spacing: 0; text-transform: none; font-size: .8rem;
      text-align: start; padding: 6px 10px; border-radius: 7px;
    }
    .lang-menu button.on { color: var(--mk-on-secondary-container); background: var(--mk-secondary-container); }
    /* the author display:grid above would beat the UA's [hidden] rule */
    .lang-menu[hidden] { display: none; }
    @keyframes rise { from { opacity: 0; transform: translateY(10px); } to { opacity: 1; transform: none; } }
    @keyframes ping {
      0% { opacity: .5; transform: translate(-50%, -50%) scale(1); }
      80%, 100% { opacity: 0; transform: translate(-50%, -50%) scale(6); }
    }
    @media (prefers-reduced-motion: reduce) { *, *::before, *::after { animation: none !important; } }
    /* The ARRANGEMENT (PAGE-02), LAST so it wins the ties: a layout that moved
       .watch would otherwise lose to body.list, which is written above and is
       exactly as specific. */
    {{.LayoutCSS}}
    /* An APPLICATION page (App): a screen of the product, not a step of the
       sign-in. The theme's surface edge to edge, no grain, no card column -
       the page draws its own frame from the top. */
    body.mk-app { display: block; place-items: normal; padding: 0 0 52px; background: var(--mk-surface); }
    body.mk-app::after { display: none; }
    /* justify-items too: a browser that aligns blocks would still shrink the
       page to its content and centre it, as the column it was. */
    body.mk-app .watch { width: 100%; display: block; justify-items: normal; text-align: start; }
  </style>
` + whenScript + `</head>
<body class="{{if .List}}list {{end}}{{if .Wide}}wide {{end}}mk-{{.Layout.Name}}{{if .Layout.Side}} side-{{.Layout.Side}}{{end}}{{if .Brand.HasBackground}} has-bg{{end}}{{if .App}} mk-app{{end}}{{if ne .Scheme "auto"}} mk-scheme-{{.Scheme}}{{end}}">
{{.BodyStart}}{{.EvalBanner}}  <main class="watch">
    {{if not .App}}<div class="brand">
    <div class="mark{{if .Brand.Meerkat}} pulse{{end}}" aria-hidden="true">
      {{if .Brand.LogoURL}}<img class="applogo{{with .Brand.LogoSize}} {{.}}{{end}}" src="{{.Brand.LogoURL}}" alt="">{{end}}
      {{if not .Brand.Meerkat}}<svg class="generic"{{if or .Brand.LogoURL .Brand.HasBackground}} style="display:none"{{end}} viewBox="0 0 56 56" fill="none" xmlns="http://www.w3.org/2000/svg">
        <rect x="3" y="3" width="50" height="50" rx="12" stroke="currentColor" stroke-width="2.5" stroke-dasharray="7 6"/>
        <circle cx="21" cy="21" r="5" fill="currentColor" opacity=".85"/>
        <path d="M12 42l11-12 8 9 5-5 8 8" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round"/>
      </svg>{{end}}
      {{if .Brand.Meerkat}}<svg class="meerkat"{{if .Brand.LogoURL}} style="display:none"{{end}} viewBox="2 4 60 60" xmlns="http://www.w3.org/2000/svg" fill="none" stroke="#CB6B4A" stroke-width="5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <circle cx="32" cy="34" r="24" fill="none"/>
        <path fill="#CB6B4A" d="M14 18C8 14 3 22 9 27M50 18C56 14 61 22 55 27"/>
        <g fill="var(--meerkat-eye)" stroke="none"><path d="M28.5 35c0 5.5-2 9-4.6 9-4.4 0-9.4-6.5-9.4-11.3 0-4.2 3.2-6.2 7.2-6.2 4.4 0 6.800 3.2 6.800 8.5ZM35.5 35c0 5.5 2 9 4.6 9 4.4 0 9.4-6.500 9.4-11.300 0-4.200-3.200-6.200-7.200-6.200-4.400 0-6.800 3.200-6.800 8.500Z"/><ellipse cx="32" cy="47" rx="4.2" ry="3.1"/></g>
      </svg>{{end}}
    </div>
    <h1 class="wordmark">{{.Brand.AppName}}{{if .Brand.Edition}}<span class="edition">{{.Brand.Edition}}</span>{{end}}</h1>
    <p class="tagline">{{.Brand.Tagline}}</p>
    </div>{{end}}
    <div class="pane">
`

// pwRulesBlock is the checklist, spliced into every page that asks for a NEW
// password. The rules are rendered SERVER-SIDE from the policy - the script
// below only ticks them - so a browser with no JavaScript still reads what is
// being asked of it instead of guessing until the form pushes back.
const pwRulesBlock = `{{if .PwRules}}      <ul class="pw-rules" data-pw-rules>
        <li>{{.T.pwRulesTitle}}</li>
        {{range .PwRules}}<li class="rule" data-rule="{{.Kind}}" data-need="{{.Need}}">{{.Label}}</li>
        {{end}}
      </ul>
{{end}}`

const flowBottom = `    {{if and .Brand.Meerkat (not .App)}}<p class="foot">on watch</p>{{end}}
    {{if or .SchemeSwitch (gt (len .Langs) 1)}}<div class="prefs">
      {{if gt (len .Langs) 1}}<div class="langbox">
        <button type="button" class="lang-toggle" id="lang-toggle" aria-haspopup="menu" title="{{.T.languages}}">
          <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true"><circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c2.5 2.4 3.8 5.6 3.8 9s-1.3 6.6-3.8 9c-2.5-2.4-3.8-5.6-3.8-9s1.3-6.6 3.8-9z"/></svg>
        </button>
        <div class="lang-menu" id="lang-menu" hidden>
          {{range .Langs}}<button type="button" data-lang="{{.}}"{{if eq . $.Lang}} class="on"{{end}}>{{index $.LangNames .}}</button>{{end}}
        </div>
      </div>{{end}}
      {{if and .SchemeSwitch (gt (len .Langs) 1)}}<span class="sep"></span>{{end}}
      {{if .SchemeSwitch}}<button type="button" class="scheme-cycle" data-scheme-next="{{.SchemeNext}}" title="{{.T.colorScheme}}">{{.SchemeIcon}}</button>{{end}}
    </div>{{end}}
    </div>
  </main>
  {{if .PoweredBy}}<p class="powered"><a href="{{.MarkURL}}" target="_blank" rel="noopener noreferrer">{{.MarkText}}</a></p>{{end}}
  {{if .TraceID}}<p class="trace-id">{{.TraceID}}</p>{{end}}
  {{if not .Preview}}<script>
  // A page in somebody's iframe drops the brand and fills the frame - the
  // compact arrangement, which is a response to a CONTEXT and not one of the
  // layouts an integrator picks. The CLIENT decides, exactly as the user
  // button does (UIF-03): the HTML served stays identical for everyone, so no
  // cache can hand one context the other's page.
  //
  // Skipped for the console's specimen: that frame is a scaled viewport whose
  // whole job is to show a full page, so answering it as a context made the
  // preview drop its background and draw every layout the same.
  if (window.self !== window.top) document.body.classList.add('mk-framed');
  </script>{{end}}
  <script>
  // Every password input gets a show/hide eye (generic: login, update,
  // profile - one place).
  (() => {
    const eye = '<svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M2 12s3.6-6.4 10-6.4S22 12 22 12s-3.6 6.4-10 6.4S2 12 2 12z"/><circle cx="12" cy="12" r="2.6"/></svg>';
    const eyeOff = '<svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M2 12s3.6-6.4 10-6.4S22 12 22 12s-3.6 6.4-10 6.4S2 12 2 12z"/><circle cx="12" cy="12" r="2.6"/><path d="M4 20 20 4"/></svg>';
    for (const inp of document.querySelectorAll('input[type="password"]')) {
      const wrap = document.createElement('div');
      wrap.className = 'pw-wrap';
      inp.parentNode.insertBefore(wrap, inp);
      wrap.appendChild(inp);
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'pw-toggle';
      btn.innerHTML = eye;
      wrap.appendChild(btn);
      btn.addEventListener('click', () => {
        const show = inp.type === 'password';
        inp.type = show ? 'text' : 'password';
        btn.innerHTML = show ? eyeOff : eye;
        inp.focus();
      });
    }
  })();
  // Every [data-copy] block gets a copy button (generic, like the eye above):
  // the clipboard API where the page is trusted, a selection otherwise - a
  // gateway reached over plain HTTP by an address is not a secure context.
  (() => {
    const icon = '<svg viewBox="0 -960 960 960" fill="currentColor" aria-hidden="true" width="16" height="16"><path d="M360-240q-33 0-56.5-23.5T280-320v-480q0-33 23.5-56.5T360-880h360q33 0 56.5 23.5T800-800v480q0 33-23.5 56.5T720-240H360Zm0-80h360v-480H360v480ZM200-80q-33 0-56.5-23.5T120-160v-520q0-17 11.5-28.5T160-720q17 0 28.5 11.5T200-680v520h400q17 0 28.5 11.5T640-120q0 17-11.5 28.5T600-80H200Zm160-240v-480 480Z"/></svg>';
    for (const el of document.querySelectorAll('[data-copy]')) {
      const wrap = document.createElement('div');
      wrap.className = 'cp-wrap';
      el.parentNode.insertBefore(wrap, el);
      wrap.appendChild(el);
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'cp-btn';
      btn.title = '{{.T.copy}}';
      btn.setAttribute('aria-label', '{{.T.copy}}');
      btn.innerHTML = icon;
      wrap.appendChild(btn);
      btn.addEventListener('click', async () => {
        const text = el.innerText.trim();
        try { await navigator.clipboard.writeText(text); }
        catch (e) {
          const rg = document.createRange(); rg.selectNodeContents(el);
          const sel = getSelection(); sel.removeAllRanges(); sel.addRange(rg);
          try { document.execCommand('copy'); } catch (e2) {}
          sel.removeAllRanges();
        }
        btn.classList.add('ok');
        setTimeout(() => btn.classList.remove('ok'), 1200);
      });
    }
  })();
  // Preferences ride cookies so the SERVER renders the next page right.
  const setPref = (k, v) => {
    document.cookie = k + '=' + v + ';path=/;max-age=31536000;SameSite=Lax';
    location.reload();
  };
  // The scheme is a preference of the PERSON, like the language just below:
  // the cookie renders the next page, the account remembers it for the next
  // browser. Signed out - which most of these pages are - the endpoint answers
  // 204 and only the cookie remains. The reload waits for the call, so the
  // page that comes back is the one the account already agrees with.
  const setScheme = (v) => {
    document.cookie = 'MEERKAT_SCHEME=' + v + ';path=/;max-age=31536000;SameSite=Lax';
    fetch('/meerkat/scheme', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ scheme: v }),
      credentials: 'same-origin',
    }).catch(() => {}).finally(() => location.reload());
  };
  const lt = document.getElementById('lang-toggle'), lm = document.getElementById('lang-menu');
  if (lt) {
    // Opened upwards from the foot of the page. If its head would leave the
    // window, the menu is pinned to the top instead and the anchor slides
    // down below the button - the whole list stays reachable, which is what
    // the control is for. The max-height above then makes it scroll.
    const place = () => {
      lm.style.bottom = '';
      const r = lm.getBoundingClientRect();
      if (r.top >= 12) return;
      // Slide it DOWN by exactly what is sticking out, from the offset the
      // stylesheet actually applied - so the correction is the overflow and
      // nothing else, whatever the rule above says today.
      const applied = parseFloat(getComputedStyle(lm).bottom) || 0;
      lm.style.bottom = (applied - (12 - r.top)) + 'px';
    };
    lt.addEventListener('click', (e) => {
      e.stopPropagation();
      lm.hidden = !lm.hidden;
      if (!lm.hidden) place();
    });
    window.addEventListener('resize', () => { if (!lm.hidden) place(); });
    document.addEventListener('click', () => { lm.hidden = true; });
  }
  // The language is a preference of the PERSON, not of the browser: the cookie
  // renders the next page right, and the account remembers it for the next
  // browser. Signed out - which is most of these pages - the endpoint answers
  // 204 and only the cookie remains, which is all there is to remember.
  for (const b of document.querySelectorAll('[data-lang]')) b.addEventListener('click', () => {
    document.cookie = 'MEERKAT_LANG=' + b.dataset.lang + ';path=/;max-age=31536000;SameSite=Lax';
    fetch('/meerkat/locale', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ locale: b.dataset.lang }),
      credentials: 'same-origin',
    }).catch(() => {}).finally(() => location.reload());
  });
  const sc = document.querySelector('[data-scheme-next]');
  if (sc) sc.addEventListener('click', () => setScheme(sc.dataset.schemeNext));

  // The password checklist ticks as you type (AUTH-10). It counts exactly what
  // the server counts, and it decides nothing: the form still submits, and the
  // server still refuses. A checklist that also blocked the button would be a
  // second implementation of the policy, and the day the two disagree it is
  // the one the person can see that gets believed.
  (() => {
    const list = document.querySelector('[data-pw-rules]');
    const form = list && list.closest('form');
    // The NEW password of THIS form - the first one asking for a new one, so
    // the confirmation and the current password are both left alone.
    const field = form && form.querySelector('input[autocomplete=new-password]');
    if (!list || !field) return;
    const rules = [...list.querySelectorAll('.rule')];
    const count = {
      // Letters WITH a case only - kana and Chinese are letters that have
      // neither, and calling them special would tick a box nobody meant.
      lower: (s) => (s.match(/\p{Ll}/gu) || []).length,
      upper: (s) => (s.match(/\p{Lu}/gu) || []).length,
      digit: (s) => (s.match(/\p{Nd}/gu) || []).length,
      special: (s) => (s.match(/[^\p{L}\p{Nd}\s]/gu) || []).length,
      // Code points, not UTF-16 units: an emoji is one character to the person
      // typing it, and the server counts runes.
      length: (s) => [...s].length,
    };
    const tick = () => {
      const v = field.value;
      list.classList.toggle('typed', v.length > 0);
      for (const li of rules) {
        const fn = count[li.dataset.rule];
        li.classList.toggle('met', !!fn && fn(v) >= Number(li.dataset.need || 0));
      }
    };
    field.addEventListener('input', tick);
    tick();
  })();

  // Signed in somewhere else: leave.
  //
  // A session that ends sends EVERY open page here at once, and asking someone
  // to sign in five times, once per tab, would be the timeout's real cost. So
  // the tab where they did it says so, and the others go back to where they
  // were on their own.
  //
  // Only a page that arrived here WITHOUT a session follows: someone who opens
  // the login page on purpose while signed in - to come back as somebody else -
  // still holds the cookie, and must not be thrown out of the form they asked
  // for.
  {{if .UntilCookie}}(() => {
    const until = (document.cookie.split('; ').find(c => c.startsWith('{{.UntilCookie}}=')) || '').split('=')[1];
    if (Number(until || 0) * 1000 > Date.now()) return;
    if (typeof BroadcastChannel !== 'function') return;
    let channel;
    try { channel = new BroadcastChannel('meerkat-session'); } catch { return; }
    channel.onmessage = (e) => {
      if (!e.data || e.data.state !== 'alive') return;
      const back = new URLSearchParams(location.search).get('next');
      location.assign(back && back.startsWith('/') && !back.startsWith('//') ? back : '/');
    };
  })();{{end}}
  </script>
  {{if .Preview}}` + previewLive + `<script>
  // NOTHING LEAVES A PREVIEW. These pages are the real ones, with real forms
  // and real links, and the console serves them from the ADMIN plane: a click
  // on "Create an account" walks the frame into the console, and a form posts
  // to a handler that was never meant to hear from a palette.
  //
  // The stubbed fetch never settles on purpose rather than as a shortcut: what
  // a page does after a call is in the .then of it, so a call that never comes
  // back leaves the page exactly as it is - which is what a preview is.
  (function () {
    window.fetch = function () { return new Promise(function () {}); };
    addEventListener('click', function (e) {
      var p = e.composedPath ? e.composedPath() : [];
      for (var i = 0; i < p.length; i++) {
        if (p[i] && p[i].tagName === 'A') { e.preventDefault(); return; }
      }
    }, true);
    addEventListener('submit', function (e) { e.preventDefault(); }, true);
  })();
  </script>{{end}}
` + localScript + `</body>
</html>`

// The username comes back filled in when the page answers a refusal that
// asks for the picture code (accountguard.go): the code is for THAT name, and
// making somebody type it again under an image they were told to copy is how
// they end up submitting a different one. The focus then goes where the work
// is left - the password.
var loginBody = `    {{if .Shut}}<h2 class="lead">{{.T.noWayIn}}</h2>
    {{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
    {{end}}
    {{if .Credentials}}<form method="post" action="login">
      {{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
      <label class="field">
        <span>{{.T.username}}</span>
        <input name="username" autocomplete="username{{if .Passkeys}} webauthn{{end}}" value="{{.Username}}"{{if not .Username}} autofocus{{end}} required>
      </label>
      <label class="field">
        <span>{{.T.password}}</span>
        <input name="password" type="password" autocomplete="current-password"{{if .Username}} autofocus{{end}} required>
      </label>
` + captchaField("/login/captcha") + `      <input type="hidden" name="next" value="{{.Next}}">
      <button type="submit">{{.T.signIn}}</button>
    </form>
    {{/* "Forgot" right under the button, not in the password's label: placed
         before the field it took a Tab of its own between the username and the
         password, and a keyboard went to the wrong page. Under the button the
         order is the one the eye follows - username, password, sign in - and
         it is where the page already put it when there is no password form. */}}
    {{if .Forgot}}<p class="back"><a href="/forgot-password">{{.T.forgotLink}}</a></p>{{end}}
    {{else if and .Error (not .Shut)}}<p class="error" role="alert">{{.Error}}</p>{{end}}
    {{/* Every other way in, together and alike: the passkey first, the
         quickest for whoever comes back, then the authorities, then a code by
         e-mail. They were scattered - buttons, three small links, and the
         passkey alone at the bottom, under the fold on a phone. */}}
    {{if or .Passkeys .Providers .SigninCode}}<div class="alts">
      {{if .Credentials}}<p class="sep">{{.T.orSignInWith}}</p>{{end}}
      {{if .Passkeys}}<button type="button" class="choice pk-btn" id="pk-login" data-next="{{.Next}}" hidden>{{.T.signInPasskey}}</button>{{end}}
      {{range .Providers}}<a class="choice" href="/login/{{.ID}}?next={{$.Next}}">{{.Name}}</a>{{end}}
      {{if .SigninCode}}<a class="choice" href="/login/code?next={{.Next}}">{{.T.signinCodeLink}}</a>{{end}}
    </div>{{end}}
    {{if and .Forgot (not .Credentials)}}<p class="back"><a href="/forgot-password">{{.T.forgotLink}}</a></p>{{end}}
    {{if .Register}}<p class="back">{{.T.newHere}} <a href="/register">{{.T.createAccount}}</a></p>{{end}}
    {{if .Passkeys}}
    <p class="error" id="pk-error" hidden></p>
    <script>
    (() => {
      const b64d = (s) => Uint8Array.from(atob(s.replace(/-/g, '+').replace(/_/g, '/')), (c) => c.charCodeAt(0));
      const b64e = (b) => btoa(String.fromCharCode(...new Uint8Array(b))).replace(/[+]/g, '-').replace(/[/]/g, '_').replace(/=+$/, '');
      const btn = document.getElementById('pk-login');
      const err = document.getElementById('pk-error');
      if (!window.PublicKeyCredential) return;
      btn.hidden = false;
      // The passkey offered in the username field's autofill as well
      // (conditional mediation), where the browser can: the button opens the
      // same ceremony in a dialog, and aborts the quiet one first - a browser
      // runs one at a time.
      let quiet = null;
      const run = async (conditional) => {
        if (!conditional) {
          if (quiet) quiet.abort();
          err.hidden = true;
        }
        const ctl = conditional ? (quiet = new AbortController()) : null;
        try {
          const start = await fetch('/login/passkey/start', { method: 'POST' }).then((r) => r.json());
          const pk = start.options.publicKey;
          pk.challenge = b64d(pk.challenge);
          (pk.allowCredentials || []).forEach((c) => { c.id = b64d(c.id); });
          const cred = await navigator.credentials.get(conditional
            ? { publicKey: pk, mediation: 'conditional', signal: ctl.signal }
            : { publicKey: pk });
          const body = {
            id: cred.id, rawId: b64e(cred.rawId), type: cred.type,
            response: {
              authenticatorData: b64e(cred.response.authenticatorData),
              clientDataJSON: b64e(cred.response.clientDataJSON),
              signature: b64e(cred.response.signature),
              userHandle: cred.response.userHandle ? b64e(cred.response.userHandle) : null,
            },
          };
          const fin = await fetch('/login/passkey/finish?challenge=' + start.challenge +
            '&next=' + encodeURIComponent(btn.dataset.next || ''), {
            method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
          });
          if (fin.redirected) { location.href = fin.url; return; }
          if (fin.ok) { location.href = '/'; return; }
          // A passkey removed here and still on the device: the browser is
          // told to forget it, so it stops offering it.
          if (fin.headers.get('X-Passkey-Unknown') && PublicKeyCredential.signalUnknownCredential) {
            try {
              await PublicKeyCredential.signalUnknownCredential({ rpId: pk.rpId || location.hostname, credentialId: body.rawId });
            } catch (_) {}
          }
          throw new Error(await fin.text());
        } catch (e) {
          // The quiet offer says nothing when it is set aside or refused:
          // nobody asked for it.
          if (conditional) return;
          err.textContent = {{.T.errPasskey}};
          err.hidden = false;
        }
      };
      btn.addEventListener('click', () => run(false));
      if (PublicKeyCredential.isConditionalMediationAvailable) {
        PublicKeyCredential.isConditionalMediationAvailable().then((ok) => { if (ok) run(true); }).catch(() => {});
      }
    })();
    </script>
    {{end}}
    {{if .Public}}<div class="public">
      <p class="eyebrow">{{.T.continueWithout}}</p>
      <nav class="public-links">
        {{range .Public}}{{if .Head}}<span class="group">{{.Group}}</span>{{end}}<a href="{{.Href}}">{{.Name}}</a>{{end}}
      </nav>
    </div>{{end}}
`

const updatePasswordBody = `    <form method="post" action="update-password">
      <h2 class="lead">{{.T.mustChangeLead}}</h2>
      {{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
      <label class="field">
        <span>{{.T.newPassword}}</span>
        <input name="password" type="password" autocomplete="new-password" autofocus required>
      </label>
` + pwRulesBlock + `      <label class="field">
        <span>{{.T.confirmPassword}}</span>
        <input name="confirm" type="password" autocomplete="new-password" required>
      </label>
      <button type="submit">{{.T.changePassword}}</button>
    </form>
    <form method="post" action="logout" class="leave">
      <button type="submit">{{.T.signOut}}</button>
    </form>
`

// pluggedBody is the halt after signing in (DEV-11): what a developer's
// machine is answering for, read once, deliberately, before starting.
//
// It INFORMS, it does not gate. Typing the destination straight into the
// address bar walks past it, and that is right - nobody can be made to read,
// and the strip at the bottom of every page goes on saying the same thing for
// as long as it stays true. What this page buys is the one moment where it is
// the only thing on screen.
const pluggedBody = `    <style>
      /* One row per developer: who, then what they are serving under it.
         Side by side, the names pushed the name of the person off the line as
         soon as there were four of them. */
      .pg-row {
        display: grid; gap: 4px; padding: 12px 14px;
        background: var(--mk-surface-container-high); color: var(--mk-on-surface);
        border: 1px solid var(--mk-outline); border-radius: var(--mk-radius-small);
      }
      .pg-who {
        font-family: var(--mk-mono); font-size: .66rem; letter-spacing: .16em;
        text-transform: uppercase; color: var(--mk-on-surface-variant);
      }
      /* A service name is an identifier, not prose: it wraps BETWEEN names and
         never inside one. flight-folder-frontend split across two lines reads
         as two services that do not exist. */
      .pg-names { font-family: var(--mk-mono); font-size: .82rem; }
      .pg-names > span { white-space: nowrap; }
    </style>
    <form method="post" action="/plugged">
      <h2 class="lead">{{.T.pluggedLead}}</h2>
      <p class="hint">{{.T.pluggedHint}}</p>
      {{range .Served}}
      <div class="pg-row">
        {{if .Who}}<span class="pg-who">{{.Who}}</span>{{end}}
        <span class="pg-names">{{range $i, $n := .Names}}{{if $i}}, {{end}}<span>{{$n}}</span>{{end}}</span>
      </div>
      {{end}}
      <input type="hidden" name="next" value="{{.Next}}">
      <button type="submit">{{.T.continue}}</button>
    </form>
`

const selectTenantBody = `    <form method="post" action="select-tenant">
      <h2 class="lead">{{.T.chooseTenantLead}}</h2>
      {{if .Why}}<p class="why">{{.Why}}</p>{{end}}
      {{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
      {{/* The membership type stays out on purpose: this is the APP side -
           administration lives on the admin port, which shows what you
           administer. */}}
      {{range .Tenants}}
      <button class="choice" type="submit" name="tenant" value="{{.TenantID}}"{{if .Closed}} disabled{{end}}>
        <span class="choice-name">{{.TenantName}}</span>
        {{if .Closed}}<span class="choice-type">{{$.T.outsideHours}}</span>{{end}}
      </button>
      {{end}}
    </form>
    <form method="post" action="logout" class="leave">
      <button type="submit">{{.T.signOut}}</button>
    </form>
`

// profileBody is the self-service profile page (data plane, "Moi" scope): the
// user's identity + a change-password form (needs the CURRENT password) + sign
// out. Avatar is generated initials - NO Gravatar, which would be an external
// request and break the offline-first rule for the flow pages.
const profileBody = `    <style>
      .avatar {
        width: 72px; height: 72px; border-radius: 50%;
        display: grid; place-items: center;
        background: var(--mk-primary); color: var(--mk-on-primary);
        font-weight: 800; font-size: 1.7rem; letter-spacing: .02em;
      }
      /* One card for who this person is: the photograph, the facts, the zone.
         They were three, because two of them happen to be forms - and the
         page read as three unrelated things about the same person. */
      .identity { gap: 0; }
      .avatar-form { justify-items: center; gap: 6px; padding-bottom: 18px; }
      /* display:grid restored HERE: the rule that carried it also carried a
         width and a margin the card now owns. */
      .identity .facts { display: grid; gap: 10px; margin: 0; }
      /* Air, not rules. The hairlines drew a line under the photograph and
         another under the organisation, which fenced off parts of one card
         that were never separate things. */
      .panel.identity > * + * { padding-top: 18px; margin-top: 0; }
      .identity .tz-form { display: grid; gap: 12px; }
      .avatar-wrap { position: relative; cursor: pointer; display: block; }
      .avatar-img { width: 72px; height: 72px; border-radius: 50%; object-fit: cover; display: block; }
      .avatar-edit {
        position: absolute; right: -4px; bottom: -2px; width: 24px; height: 24px;
        display: grid; place-items: center; font-size: .8rem; border-radius: 50%;
        background: var(--mk-surface-container-high); border: 1px solid var(--mk-outline);
        color: var(--mk-on-surface-variant);
      }
      .avatar-wrap:hover .avatar-edit { color: var(--mk-secondary); border-color: var(--mk-secondary); }
      /* The same round control in two states: a pencil that opens the file
         picker, or a cross that takes the photograph off. Replacing one with
         a photo is then two deliberate acts, and no page carries a standing
         "remove" line under someone's face. */
      .avatar-drop {
        padding: 0; box-shadow: none; font-size: 1rem; line-height: 1; cursor: pointer;
      }
      .avatar-drop:hover {
        color: var(--mk-error); border-color: var(--mk-error);
        background: var(--mk-surface-container-high); filter: none; box-shadow: none; transform: none;
      }
      .facts { gap: 10px; }
      .facts > div { display: flex; justify-content: space-between; align-items: baseline; gap: 14px; }
      .facts dt {
        font-family: var(--mk-mono); font-size: .62rem; letter-spacing: .16em;
        text-transform: uppercase; color: var(--mk-on-surface-variant);
      }
      .facts dd { margin: 0; text-align: end; overflow-wrap: anywhere; font-size: .92rem; }
      .notice {
        margin: 0; padding: 9px 12px; border-radius: var(--mk-radius-small);
        color: var(--mk-on-tertiary-container); font-size: .82rem;
        background: var(--mk-tertiary-container);
        border: 1px solid color-mix(in srgb, var(--mk-tertiary) 30%, transparent);
      }
      form.signout { margin-top: 14px; }
      .mfa-link {
        display: flex; align-items: center; gap: 12px; width: 100%;
        margin: 6px 0 2px; padding: 13px 16px; text-decoration: none;
        background: var(--mk-surface-container-high); color: var(--mk-on-surface);
        border: 1px solid var(--mk-outline); border-radius: var(--mk-radius-small);
        transition: border-color .15s;
      }
      .mfa-link:hover { border-color: var(--mk-secondary); }
      .mfa-link .mfa-label { flex: 1; font-size: .9rem; }
      .mfa-link .mfa-state {
        font-family: var(--mk-mono); font-size: .62rem; letter-spacing: .14em;
        text-transform: uppercase; color: var(--mk-on-surface-variant);
      }
      .mfa-link .mfa-state.on { color: var(--mk-tertiary); }
      /* The way back into the applications: ONE control, a field high - a
         button, or a list with its Open button on the same line. */
      .apps-btn {
        display: block; margin: 14px 0 0; padding: 12px; text-align: center; text-decoration: none;
        border-radius: var(--mk-radius-small); background: var(--mk-primary); color: var(--mk-on-primary);
        font-size: .95rem; font-weight: 700; letter-spacing: .02em;
        overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
      }
      .apps-btn:hover { filter: brightness(1.06); }
      .apps-btn:focus-visible, .apps-open:focus-visible { outline: 2px solid var(--mk-primary); outline-offset: 2px; }
      .apps-pick { display: flex; align-items: stretch; gap: 8px; margin: 14px 0 0; }
      .apps-select {
        flex: 1; min-width: 0; padding: 11px 13px; border-radius: var(--mk-radius-small);
        border: 1px solid var(--mk-outline); background: var(--mk-surface-container-high);
        color: var(--mk-on-surface); font: inherit; font-size: .92rem; cursor: pointer;
      }
      .apps-select:focus {
        outline: none; border-color: var(--mk-primary);
        box-shadow: 0 0 0 3px color-mix(in srgb, var(--mk-primary) 22%, transparent);
      }
      .apps-select option, .apps-select optgroup {
        background: var(--mk-surface-container-high); color: var(--mk-on-surface);
      }
      .apps-open { margin: 0; padding: 0 18px; box-shadow: none; }
      .apps-open:hover { box-shadow: none; }
      .apps-open[disabled] { opacity: .45; cursor: default; filter: none; }
      /* Signing out is not a card and not a primary action: it is the way out,
         and it should not look like the thing to click next. */
      .signout {
        margin-top: 18px; padding: 0; background: none; border: 0;
        box-shadow: none; backdrop-filter: none; animation: none;
      }
      .signout::before { display: none; }
      /* A surface, like every other block: transparent with a hairline is
         legible on a plain page and gone on a photograph, which is the only
         kind of page an integrator actually ships. The colour is what says
         "this is the way out", not the absence of a background. */
      .leave {
        margin: 0; width: 100%; box-shadow: none;
        color: var(--mk-error); font-size: .88rem; font-weight: 600; padding: 13px 16px;
        background: color-mix(in srgb, var(--mk-surface-container) calc(82% + 18% * (1 - var(--mk-glow, 1))), transparent);
        backdrop-filter: blur(calc(6px * var(--mk-glow, 1)));
        border: 1px solid color-mix(in srgb, var(--mk-error) 45%, transparent);
      }
      .leave:hover {
        filter: none; box-shadow: none;
        background: color-mix(in srgb, var(--mk-error) 14%, var(--mk-surface-container));
        border-color: var(--mk-error);
      }
      /* One zone list, and under it the two things a visitor asks of it:
         what time is it there, and the buttons that SAY what they do. */
      .tz-form { width: 100%; margin: 2px 0 12px; display: grid; gap: 8px; text-align: start; }
      .tz-title {
        font-family: var(--mk-mono); font-size: .62rem; letter-spacing: .16em;
        text-transform: uppercase; color: var(--mk-on-surface-variant);
      }
      /* The field, and UTC beside it: the one zone people pick on purpose,
         one click away instead of a scroll through the world. */
      .tz-row { display: flex; gap: 8px; align-items: stretch; }
      .tz-row > .tz-btn { margin: 0; align-self: stretch; }
      /* Our own chevron, the browser's sat on the field's edge: drawn in the
         text's colour, centred, clear of the border. */
      .tz-field { position: relative; flex: 1; min-width: 0; display: flex; }
      .tz-field::after {
        content: ''; position: absolute; right: 14px; top: 50%; width: 7px; height: 7px;
        border-right: 1.5px solid var(--mk-on-surface-variant); border-bottom: 1.5px solid var(--mk-on-surface-variant);
        transform: translateY(-70%) rotate(45deg); pointer-events: none;
      }
      .tz-select {
        width: 100%; padding: 9px 36px 9px 10px; border-radius: var(--mk-radius-small);
        font: inherit; font-size: .85rem; border: 1px solid var(--mk-outline);
        background: var(--mk-surface-container-high); color: var(--mk-on-surface);
        appearance: none; -webkit-appearance: none;
      }
      .tz-select:focus { outline: none; border-color: var(--mk-primary); }
      .tz-actions { display: flex; align-items: center; gap: 8px; }
      .tz-now { flex: 1; font-family: var(--mk-mono); font-size: .72rem; color: var(--mk-on-surface-variant); }
      .tz-btn {
        border: 1px solid var(--mk-outline); background: transparent; color: inherit;
        border-radius: var(--mk-radius-small); padding: 7px 14px; cursor: pointer;
        font: inherit; font-size: .78rem; transition: border-color .15s, opacity .15s;
      }
      .tz-btn:hover { border-color: var(--mk-secondary); }
      .tz-save { background: var(--mk-primary); color: var(--mk-on-primary); border-color: transparent; font-weight: 600; }
      .tz-save:hover { border-color: transparent; }
      .tz-btn[disabled] { opacity: .4; cursor: default; }
      .tz-btn[disabled]:hover { border-color: var(--mk-outline); }
      /* the address, and the pencil that fills it in */
      .em-none { color: var(--mk-on-surface-variant); font-style: italic; }
      /* The pencil sits BEFORE the address and never wraps: a long address
         breaks inside itself, it does not push the pencil to a line of its own. */
      .em-line { display: flex; justify-content: flex-end; align-items: baseline; gap: 6px; min-width: 0; }
      .em-line .em-value, .em-line .em-none { min-width: 0; }
      .em-edit {
        flex: none; margin: 0; padding: 0 4px; border: 0; background: none; box-shadow: none;
        color: var(--mk-on-surface-variant); cursor: pointer; font-size: .8rem; line-height: 1;
      }
      .em-edit:hover { color: var(--mk-secondary); filter: none; box-shadow: none; transform: none; }
      /* The other addresses, under the account's own: the same line, lighter,
         each with what can be done to it before it. */
      .em-other { flex-wrap: wrap; }
      .em-other .em-value { color: var(--mk-on-surface-variant); overflow-wrap: anywhere; text-align: right; }
      /* What an unconfirmed address still waits for, on a line of its own
         under it: beside the address it squeezed it into a column of letters. */
      .em-state { flex: 0 0 100%; display: flex; justify-content: flex-end; align-items: center; gap: 8px; }
      .em-other form { display: contents; }
      .em-pending { font-size: .7rem; font-style: italic; color: var(--mk-on-surface-variant); white-space: nowrap; }
      .em-send {
        flex: none; margin: 0; padding: 2px 8px; font-size: .7rem; background: transparent; color: inherit;
        border: 1px solid var(--mk-outline); box-shadow: none; white-space: nowrap;
      }
      .em-send:hover { filter: none; box-shadow: none; border-color: var(--mk-secondary); }
      .em-which { margin: 0 0 14px; font-size: .85rem; overflow-wrap: anywhere; }
      .em-dialog {
        border: 1px solid var(--mk-outline); border-radius: var(--mk-radius);
        background: var(--mk-surface-container); color: var(--mk-on-surface);
        padding: 20px; width: min(360px, 92vw);
      }
      .em-dialog::backdrop { background: color-mix(in srgb, var(--mk-night) 60%, transparent); }
      .em-dialog form { margin: 0; padding: 0; background: none; border: 0; animation: none; }
      .em-dialog form::before { content: none; }
      .em-title { margin: 0 0 14px; font-size: .95rem; }
      .em-hint { margin: 10px 0 0; font-size: .74rem; color: var(--mk-on-surface-variant); }
      .em-actions { display: flex; justify-content: flex-end; gap: 8px; margin-top: 16px; }
      .em-cancel {
        margin: 0; background: transparent; color: inherit; border: 1px solid var(--mk-outline);
        box-shadow: none; font-size: .82rem; padding: 8px 14px;
      }
      .em-cancel:hover { filter: none; box-shadow: none; border-color: var(--mk-secondary); }
      .em-save { margin: 0; font-size: .82rem; padding: 8px 16px; }
      /* The person on top, in two columns - who they are on the left, how
         their dates and amounts read on the right - and under it where they
         go from here: the account's pages side by side, the applications,
         the way out. One column when the card is narrow. */
      .id-who, .id-prefs { display: grid; gap: 18px; align-content: start; }
      .id-who .avatar-form { padding-bottom: 0; }
      .id-prefs .tz-form { margin: 0; }
      .hub-links { display: grid; grid-template-columns: repeat(auto-fit, minmax(190px, 1fr)); gap: 10px; margin-top: 14px; }
      .hub-links .mfa-link { margin: 0; }
      .hub-links .mfa-label { text-align: start; }
    </style>
    {{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
    {{if .Notice}}<p class="notice">{{.Notice}}</p>{{end}}
    <div class="panel identity">
    <div class="cols">
    <div class="id-who">
    <form method="post" action="/profile/avatar" enctype="multipart/form-data" class="avatar-form">
      {{if .Avatar}}
      <span class="avatar-wrap">
        <img class="avatar-img" src="{{.Avatar}}" alt="">
        <button class="avatar-edit avatar-drop" type="submit" name="step" value="clear"
                title="{{.T.removePhoto}}" aria-label="{{.T.removePhoto}}">&times;</button>
      </span>
      {{else}}
      <label class="avatar-wrap" title="{{.T.changePhoto}}">
        <div class="avatar">{{.Initials}}</div>
        <span class="avatar-edit" aria-hidden="true">&#9998;</span>
        <input type="file" name="avatar" accept="image/png,image/jpeg,image/webp" onchange="this.form.submit()" hidden>
      </label>
      {{end}}
    </form>
    <dl class="facts">
      <div><dt>{{.T.factUser}}</dt><dd>{{.Username}}</dd></div>
      {{if .Fullname}}<div><dt>{{.T.factName}}</dt><dd>{{.Fullname}}</dd></div>{{end}}
      <!-- The address is the one fact someone may be MISSING, and it is the
           one that lets them back in when they lose their password. So the
           line is always there, empty and editable, rather than hidden until
           an administrator fills it in for them. -->
      <div><dt>{{.T.factEmail}}</dt><dd class="em-line">
        {{if .CanAddEmail}}<button type="button" class="em-edit" id="em-add" aria-label="{{.T.otherEmailAdd}}" title="{{.T.otherEmailAdd}}">+</button>{{end}}
        <button type="button" class="em-edit" id="em-open" aria-label="{{.T.emailEdit}}" title="{{.T.emailEdit}}">&#9998;</button>
        {{if .Email}}<span class="em-value">{{.Email}}</span>{{else}}<span class="em-none">{{.T.emailNone}}</span>{{end}}
      </dd></div>
      <!-- The other addresses the account is known by (AUTH-26): they
           recognise the person at an authority, and no mail goes to them. One
           the person asked for, or an administrator typed, waits for the
           person to confirm it, and can be taken back meanwhile. -->
      {{range .OtherEmails}}<div><dt></dt><dd class="em-line em-other">
        <button type="button" class="em-edit em-drop" data-email="{{.Email}}" aria-label="{{$.T.otherEmailRemove}}" title="{{$.T.otherEmailRemove}}">&#10005;</button>
        <span class="em-value">{{.Email}}</span>
        {{if not .Confirmed}}<span class="em-state">
          <span class="em-pending">{{$.T.otherEmailPending}}</span>
          {{if $.MailReady}}<form method="post" action="/profile/emails/confirm">
            <input type="hidden" name="email" value="{{.Email}}">
            <button type="submit" class="em-send">{{$.T.otherEmailConfirm}}</button>
          </form>{{end}}
        </span>{{end}}
      </dd></div>{{end}}
      {{if .TenantName}}<div><dt>{{.T.factOrganisation}}</dt><dd>{{.TenantName}}</dd></div>{{end}}
    </dl>
    </div>
    {{if or .TimezoneOn .CurrencyOn}}<div class="id-prefs">
    {{if .TimezoneOn}}
    <form method="post" action="/profile/timezone" class="tz-form" id="tz-form">
      <label class="tz-title" for="tz">{{.T.timezone}}</label>
      <div class="tz-row">
        <span class="tz-field"><select name="timezone" id="tz" class="tz-select"><option value="{{.Timezone}}">{{.Timezone}}</option></select></span>
        <button type="button" class="tz-btn" id="tz-utc">UTC</button>
      </div>
      <div class="tz-actions">
        <span class="tz-now" id="tz-now"></span>
        <button type="button" class="tz-btn" id="tz-detect">{{.T.tzDetect}}</button>
        <button type="submit" class="tz-btn tz-save" id="tz-save">{{.T.tzSave}}</button>
      </div>
    </form>
    {{end}}
    {{if .CurrencyOn}}
    <form method="post" action="/profile/currency" class="tz-form" id="cur-form">
      <label class="tz-title" for="cur">{{.T.currency}}</label>
      <div class="tz-row">
        <span class="tz-field"><select name="currency" id="cur" class="tz-select"><option value="">{{.T.currencyBrowser}}{{if .CurrencyBrowser}} ({{.CurrencyBrowser}}){{end}}</option>{{if .Currency}}<option value="{{.Currency}}" selected>{{.Currency}}</option>{{end}}</select></span>
      </div>
      <div class="tz-actions">
        <span class="tz-now" id="cur-sample"></span>
        <button type="submit" class="tz-btn tz-save" id="cur-save">{{.T.tzSave}}</button>
      </div>
    </form>
    {{end}}
    </div>{{end}}
    </div>
    </div>
    <dialog id="em-dialog" class="em-dialog">
      <form method="post" action="/profile/email">
        <p class="em-title">{{.T.emailEdit}}</p>
        <label class="field">
          <span>{{.T.email}}</span>
          <input name="email" type="email" value="{{.Email}}" autocomplete="email" required>
        </label>
        {{if .HasPassword}}<label class="field">
          <span>{{.T.currentPassword}}</span>
          <input name="current" type="password" autocomplete="current-password" required>
        </label>{{end}}
        <p class="em-hint">{{.T.emailHint}}</p>
        <div class="em-actions">
          <button type="button" class="em-cancel" id="em-cancel">{{.T.cancel}}</button>
          <button type="submit" class="em-save">{{.T.tzSave}}</button>
        </div>
      </form>
    </dialog>
    {{if .CanAddEmail}}<dialog id="em-add-dialog" class="em-dialog">
      <form method="post" action="/profile/emails">
        <p class="em-title">{{.T.otherEmailAdd}}</p>
        <label class="field">
          <span>{{.T.email}}</span>
          <input name="email" type="email" autocomplete="email" required>
        </label>
        {{if .HasPassword}}<label class="field">
          <span>{{.T.currentPassword}}</span>
          <input name="current" type="password" autocomplete="current-password" required>
        </label>{{end}}
        <p class="em-hint">{{.T.otherEmailHint}}</p>
        <div class="em-actions">
          <button type="button" class="em-cancel" data-close>{{.T.cancel}}</button>
          <button type="submit" class="em-save">{{.T.mailEmailChangeCta}}</button>
        </div>
      </form>
    </dialog>{{end}}
    {{if .OtherEmails}}<dialog id="em-drop-dialog" class="em-dialog">
      <form method="post" action="/profile/emails/remove">
        <p class="em-title">{{.T.otherEmailRemove}}</p>
        <p class="em-which" id="em-drop-which"></p>
        <input type="hidden" name="email" id="em-drop-email">
        {{if .HasPassword}}<label class="field">
          <span>{{.T.currentPassword}}</span>
          <input name="current" type="password" autocomplete="current-password" required>
        </label>{{end}}
        <div class="em-actions">
          <button type="button" class="em-cancel" data-close>{{.T.cancel}}</button>
          <button type="submit" class="em-save">{{.T.issueRemove}}</button>
        </div>
      </form>
    </dialog>{{end}}
    <script>
    (() => {
      // A native <dialog>: modal, focus-trapped and Escape-closable without a
      // line of framework, which is the whole bargain of these pages.
      const dlg = document.getElementById('em-dialog');
      const open = document.getElementById('em-open');
      if (!dlg || !open) return;
      open.addEventListener('click', () => dlg.showModal());
      document.getElementById('em-cancel').addEventListener('click', () => dlg.close());
      // The other addresses: one dialog to add, one to remove, the address
      // being removed named in it.
      const add = document.getElementById('em-add-dialog');
      const plus = document.getElementById('em-add');
      if (add && plus) plus.addEventListener('click', () => add.showModal());
      const drop = document.getElementById('em-drop-dialog');
      if (drop) {
        document.querySelectorAll('.em-drop').forEach((b) => b.addEventListener('click', () => {
          document.getElementById('em-drop-email').value = b.dataset.email;
          document.getElementById('em-drop-which').textContent = b.dataset.email;
          drop.showModal();
        }));
      }
      document.querySelectorAll('.em-dialog [data-close]').forEach((b) =>
        b.addEventListener('click', () => b.closest('dialog').close()));
    })();
    </script>
    <!-- The zone is what renders this person's dates, on BOTH planes: an
         application's pages on one side, and the console's own screens on the
         other - the scheduler shows the hour of a run in it, or in UTC, on a
         switch. It used to be hidden here, back when the console read every
         date the browser's way and this would have been a setting with no
         visible effect on the screen offering it. -->
    {{if .TimezoneOn}}
    <script>
    (() => {
      // The zone list comes from the BROWSER (Intl.supportedValuesOf), not from
      // a table shipped in the binary: it is already there, it is current, and
      // the server only has to agree that the name exists (time.LoadLocation).
      const sel = document.getElementById('tz');
      const now = document.getElementById('tz-now');
      const save = document.getElementById('tz-save');
      const detect = document.getElementById('tz-detect');
      const zones = (Intl.supportedValuesOf ? Intl.supportedValuesOf('timeZone') : []).slice();
      if (!zones.length) return; // very old browser: keep the plain field
      // UTC itself is not in that list (it holds the places, not the
      // reference), and it is a choice somebody makes on purpose: offered.
      if (!zones.includes('UTC')) zones.push('UTC');
      const saved = {{.Timezone}};
      // Offset in minutes, now: it groups the list and it is what the clock
      // line spells out, so nobody has to know a city to read the field.
      const offsetOf = (zone) => {
        try {
          const s = new Intl.DateTimeFormat('en-US', { timeZone: zone, timeZoneName: 'longOffset' })
            .formatToParts(new Date()).find(p => p.type === 'timeZoneName').value;
          const m = /GMT([+-])(\d{2}):?(\d{2})?/.exec(s);
          if (!m) return 0;
          return (m[1] === '-' ? -1 : 1) * (parseInt(m[2], 10) * 60 + parseInt(m[3] || '0', 10));
        } catch { return 0; }
      };
      const label = (mins) => {
        const sign = mins < 0 ? '-' : '+';
        const a = Math.abs(mins);
        return 'UTC' + sign + String(Math.floor(a / 60)).padStart(2, '0') + ':' + String(a % 60).padStart(2, '0');
      };
      const byZone = new Map(zones.map(z => [z, offsetOf(z)]));
      // One optgroup per offset, offsets in order: the whole world in one
      // field, and the native keyboard search still jumps to a zone name.
      const groups = new Map();
      for (const z of zones.sort()) {
        const off = byZone.get(z);
        if (!groups.has(off)) groups.set(off, []);
        groups.get(off).push(z);
      }
      sel.replaceChildren(...[...groups.keys()].sort((a, b) => a - b).map(off => {
        const g = document.createElement('optgroup');
        g.label = label(off);
        g.append(...groups.get(off).map(z => {
          const o = document.createElement('option');
          o.value = z; o.textContent = z;
          return o;
        }));
        return g;
      }));
      // Nothing stored (or a zone this browser does not know): the field says
      // so - the browser's zone, named - and Detect picks that zone for good.
      const mine = Intl.DateTimeFormat().resolvedOptions().timeZone;
      // First, no choice at all: every screen then follows the browser.
      const follow = document.createElement('option');
      follow.value = '';
      follow.textContent = {{.T.tzBrowser}} + (byZone.has(mine) ? ' (' + mine + ')' : '');
      sel.prepend(follow);
      sel.value = byZone.has(saved) ? saved : '';
      // The clock is the explanation: pick a zone, read the time it is there.
      const tick = () => {
        const z = sel.value || mine;
        if (!byZone.has(z)) { now.textContent = ''; return; }
        const t = new Intl.DateTimeFormat('en-GB', { timeZone: z, hourCycle: 'h23', hour: '2-digit', minute: '2-digit' }).format(new Date());
        now.textContent = t + '  ' + label(byZone.get(z));
      };
      const refresh = () => { tick(); save.disabled = sel.value === saved; };
      sel.onchange = refresh;
      detect.onclick = () => { if (byZone.has(mine)) { sel.value = mine; refresh(); } };
      document.getElementById('tz-utc').onclick = () => { sel.value = 'UTC'; refresh(); };
      detect.disabled = !byZone.has(mine);
      refresh();
      setInterval(tick, 30000);
    })();
    </script>
    {{end}}
    {{if .CurrencyOn}}
    <script>
    (() => {
      // The codes come from the browser too (Intl.supportedValuesOf), named
      // in the page's language; the server checks the code is ISO 4217.
      const sel = document.getElementById('cur');
      const sample = document.getElementById('cur-sample');
      const save = document.getElementById('cur-save');
      const saved = {{.Currency}};
      const lang = document.documentElement.lang || 'en';
      const codes = (Intl.supportedValuesOf ? Intl.supportedValuesOf('currency') : []).slice();
      if (codes.length) {
        if (saved && !codes.includes(saved)) codes.push(saved);
        let names = null;
        try { names = new Intl.DisplayNames([lang], { type: 'currency' }); } catch {}
        const none = sel.options[0];
        sel.replaceChildren(none, ...codes.sort().map(c => {
          const o = document.createElement('option');
          o.value = c;
          const n = names ? names.of(c) : '';
          o.textContent = n && n !== c ? c + ' - ' + n : c;
          return o;
        }));
        sel.value = saved;
      }
      // An amount written in the chosen currency, the way an application
      // using this language would write it: the choice, seen.
      const browser = {{.CurrencyBrowser}};
      const refresh = () => {
        let t = '';
        const c = sel.value || browser;
        if (c) {
          try { t = new Intl.NumberFormat(lang, { style: 'currency', currency: c }).format(1234.5); } catch {}
        }
        sample.textContent = t;
        save.disabled = sel.value === saved;
      };
      sel.onchange = refresh;
      refresh();
    })();
    </script>
    {{end}}
    <div class="hub-links">
    <a class="mfa-link" href="/profile/security">
      <span class="mfa-label">{{.T.security}}</span>
      <span class="mfa-state">&rsaquo;</span>
    </a>
    {{if .MobileApp}}
    <a class="mfa-link" href="/profile/mobile">
      <span class="mfa-label">{{.T.titleMobile}}</span>
      <span class="mfa-state">&rsaquo;</span>
    </a>
    {{end}}
    {{if .IsDev}}
    <a class="mfa-link" href="/profile/dev">
      <span class="mfa-label">{{.T.developer}}</span>
      <span class="mfa-state">&rsaquo;</span>
    </a>
    {{end}}
    </div>
    {{with .Apps}}{{if .Href}}
    <a class="apps-btn" href="{{.Href}}">{{.Label}}</a>
    {{else}}
    <div class="apps-pick">
      <select class="apps-select" id="apps-select" aria-label="{{.Label}}">
        <option value="" selected disabled hidden>{{.Label}}</option>
        {{range .Groups}}{{if .Label}}<optgroup label="{{.Label}}">{{range .Links}}<option value="{{.Href}}">{{.Name}}</option>{{end}}</optgroup>{{else}}{{range .Links}}<option value="{{.Href}}">{{.Name}}</option>{{end}}{{end}}{{end}}
      </select>
      <button type="button" class="apps-open" id="apps-open" disabled>{{$.T.openApp}}</button>
    </div>
    <script>
    (() => {
      // Choosing with the pointer is a decision, and goes at once. The arrow
      // keys on a closed list only move the choice - which is how a keyboard
      // reads a list - so Enter, or the Open button beside it, goes.
      const sel = document.getElementById('apps-select');
      const open = document.getElementById('apps-open');
      if (!sel || !open) return;
      // Only a path of this site or a web address is ever followed.
      const go = () => {
        const v = sel.value;
        if ((v.startsWith('/') && !v.startsWith('//')) || v.startsWith('https://') || v.startsWith('http://')) {
          location.assign(v);
        }
      };
      let pointer = false;
      sel.addEventListener('pointerdown', () => { pointer = true; });
      sel.addEventListener('keydown', (e) => {
        pointer = false;
        if (e.key === 'Enter') { e.preventDefault(); go(); }
      });
      sel.addEventListener('change', () => {
        open.disabled = !sel.value;
        if (pointer) go();
      });
      open.addEventListener('click', go);
    })();
    </script>
    {{end}}{{end}}
    {{if .Console}}<p class="back"><a href="/">{{.T.backToConsole}}</a></p>{{end}}
    <form method="post" action="logout" class="signout">
      <button class="leave" type="submit">{{.T.signOut}}</button>
    </form>
`

// profileSecurityBody groups everything security: the second factor, the
// password, and the passkeys - reached from the profile hub.
const profileSecurityBody = `    <style>
      .mfa-link {
        display: flex; align-items: center; gap: 12px; width: 100%;
        margin: 0; padding: 13px 16px; text-decoration: none;
        background: var(--mk-surface-container-high); color: var(--mk-on-surface);
        border: 1px solid var(--mk-outline); border-radius: var(--mk-radius-small);
        transition: border-color .15s;
      }
      .mfa-link:hover { border-color: var(--mk-secondary); }
      .mfa-link .mfa-label { flex: 1; font-size: .9rem; text-align: start; }
      .mfa-link .mfa-state {
        font-family: var(--mk-mono); font-size: .62rem; letter-spacing: .14em;
        text-transform: uppercase; color: var(--mk-on-surface-variant);
      }
      .mfa-link .mfa-state.on { color: var(--mk-tertiary); }
      .sec-group { display: grid; gap: 8px; }
      .sec-group .eyebrow { margin-bottom: 2px; }
    </style>
    {{/* Two groups a person can tell apart: how they get in, and where they
         are in. Seven alike rows in one list hid "where am I signed in"
         under a word nobody reads that way. Side by side when the card has
         the room. */}}
    <div class="panel">
      <h2>{{.T.security}}</h2>
      {{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
      <div class="cols">
        <div class="sec-group">
          <p class="eyebrow">{{.T.secSignIn}}</p>
          {{if .HasPassword}}<a class="mfa-link" href="/profile/password">
            <span class="mfa-label">{{.T.changePasswordLead}}</span>
            <span class="mfa-state">&rsaquo;</span>
          </a>{{end}}
          <a class="mfa-link" href="/profile/mfa">
            <span class="mfa-label">{{.T.twoFactor}}</span>
            <span class="mfa-state{{if .MFAEnrolled}} on{{end}}">{{if .MFAEnrolled}}{{.T.mfaOn}}{{else if .MFARequired}}{{.T.mfaRequired}}{{else}}{{.T.mfaOff}}{{end}}</span>
          </a>
          {{if .PasskeysAllowed}}
          <a class="mfa-link" href="/profile/passkeys">
            <span class="mfa-label">{{.T.passkeys}}</span>
            <span class="mfa-state">{{if .Passkeys}}{{len .Passkeys}}{{end}} &rsaquo;</span>
          </a>
          {{end}}
          {{if .PhoneApproval}}
          <a class="mfa-link" href="/profile/phone">
            <span class="mfa-label">{{.T.phoneProfileTitle}}</span>
            <span class="mfa-state">&rsaquo;</span>
          </a>
          {{end}}
          {{if .Authorities}}
          <a class="mfa-link" href="/profile/authorities">
            <span class="mfa-label">{{.T.authorities}}</span>
            <span class="mfa-state">{{if .ConnectedCount}}{{.ConnectedCount}}{{end}} &rsaquo;</span>
          </a>
          {{end}}
          {{if .APITokens}}
          <a class="mfa-link" href="/profile/tokens">
            <span class="mfa-label">{{.T.apiTokens}}</span>
            <span class="mfa-state">&rsaquo;</span>
          </a>
          {{end}}
        </div>
        <div class="sec-group">
          <p class="eyebrow">{{.T.secActivity}}</p>
          <a class="mfa-link" href="/profile/sessions">
            <span class="mfa-label">{{.T.sessionsActive}}</span>
            <span class="mfa-state">&rsaquo;</span>
          </a>
          <a class="mfa-link" href="/profile/history">
            <span class="mfa-label">{{.T.signinHistory}}</span>
            <span class="mfa-state">&rsaquo;</span>
          </a>
        </div>
      </div>
    </div>
    <p class="back"><a href="/profile">{{.T.backToProfile}}</a></p>
`

// profileDevBody is the DEVELOPER hub: one entry per developer tool. Two for
// now - the public certificate (to plug services) and the API documentation -
// and room for more (the install command will land next to the cert). Each
// entry is a two-line link: what it is, and a short why.
const profileDevBody = `    <style>
      /* The tools side by side, as many as the card holds. */
      .dev-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(260px, 1fr)); gap: 10px; }
      .dev-link {
        width: 100%; display: grid; gap: 3px; align-content: start; text-align: start;
        padding: 12px 14px; margin: 0;
        border: 1px solid var(--mk-outline); border-radius: var(--mk-radius-small);
        background: var(--mk-surface-container); text-decoration: none;
      }
      .dev-link:hover { border-color: var(--mk-secondary); filter: none; box-shadow: none; transform: none; }
      .dev-link .dl-row { display: flex; align-items: baseline; justify-content: space-between; gap: 12px; }
      .dev-link .dl-label { font-size: .95rem; color: var(--mk-on-surface); }
      .dev-link .dl-state {
        font-family: var(--mk-mono); font-size: .62rem; letter-spacing: .14em;
        text-transform: uppercase; color: var(--mk-on-surface-variant);
      }
      .dev-link .dl-state.on { color: var(--mk-tertiary); }
      .dev-link .dl-desc { margin: 0; font-size: .76rem; color: var(--mk-on-surface-variant); }
    </style>
    <div class="panel">
    <h2>{{.T.developer}}</h2>
    {{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
    <div class="dev-grid">
    {{if .PlugOpen}}
    <a class="dev-link" href="/profile/dev/key">
      <span class="dl-row">
        <span class="dl-label">{{.T.devKey}}</span>
        <span class="dl-state{{if .Keys}} on{{end}}">{{if .Keys}}{{if eq (len .Keys) 1}}{{.T.devKeyOne}}{{else}}{{printf .T.devKeyMany (len .Keys)}}{{end}}{{else}}&rsaquo;{{end}}</span>
      </span>
      <p class="dl-desc">{{.T.devPlugKeyDesc}}</p>
    </a>
    {{end}}
    <a class="dev-link" href="/meerkat/apidocs/">
      <span class="dl-row">
        <span class="dl-label">{{.T.devApiDocs}}</span>
        <span class="dl-state">&rsaquo;</span>
      </span>
      <p class="dl-desc">{{.T.devApiDocsDesc}}</p>
    </a>
    </div>
    </div>
    <p class="back"><a href="/profile">{{.T.backToProfile}}</a></p>
`

// profileDevKeyBody is the key sub-page: paste a PUBLIC SSH key so plugged
// services authenticate AS YOU. (The install command will join it here.)
//
// A key rather than a signed certificate, and the page says why in one line:
// removing it takes effect at once. A certificate would carry its own validity
// and go on being accepted until it expired, which is the whole reason the
// certificate authority was examined and dropped.
const profileDevKeyBody = `    <style>
      /* The fingerprint is the whole point of this page: it is what someone
         compares against what plug pubkey printed, before believing the deposit
         Its own line, whole, in mono - beside a label it wrapped mid-hash and
         two halves of one hash compare as neither. */
      .dk-fact { display: grid; gap: 3px; }
      .dk-key { grid-template-columns: minmax(0, 1fr) auto; align-items: center; }
      .dk-label {
        font-family: var(--mk-mono); font-size: .62rem; letter-spacing: .16em;
        text-transform: uppercase; color: var(--mk-on-surface-variant);
      }
      .dk-value { font-family: var(--mk-mono); font-size: .78rem; overflow-wrap: anywhere; }
      .dk-comment { font-size: .78rem; color: var(--mk-on-surface-variant); }
      .dk-form textarea {
        width: 100%; resize: vertical; padding: 8px 10px;
        font-family: var(--mk-mono); font-size: .68rem;
        background: var(--mk-surface-container); color: var(--mk-on-surface);
        border: 1px solid var(--mk-outline); border-radius: var(--mk-radius-small);
      }
      .dk-hint { margin: 0; font-size: .74rem; color: var(--mk-on-surface-variant); }
      /* Removing is not the action of the page, so it keeps no weight - no
         fill, no border. But it IS destructive, and it wears the error colour
         from the start rather than only under the cursor: a hand should learn
         what a control does before it is over it, not from the reaction.
         Right-aligned, away from the reading edge, where a destructive control
         is not the next thing a finger lands on. */
      .dk-clear {
        margin: 0; padding: 2px 0; border: 0; background: none; box-shadow: none;
        color: var(--mk-error); font-size: .78rem; cursor: pointer; justify-self: end;
      }
      .dk-clear:hover { filter: none; box-shadow: none; transform: none; text-decoration: underline; }
      .dk-steps { display: grid; gap: 6px; }
      .dk-mine { display: grid; gap: 16px; }
      .dk-steps pre {
        margin: 0; padding: 10px 12px; white-space: pre-wrap; overflow-wrap: anywhere;
        font-family: var(--mk-mono); font-size: .7rem; line-height: 1.7;
        text-align: start; user-select: all;
        background: var(--mk-surface-container); color: var(--mk-on-surface);
        border: 1px solid var(--mk-outline); border-radius: var(--mk-radius-small);
      }
    </style>
    <div class="panel">
    <h2>{{.T.devKeysLead}}</h2>
    {{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
    <div class="cols">
    <div class="dk-mine">
    {{/* One key per workstation: plug keeps a pair per profile, so a second
         machine is a second key, and removing one closes that machine alone. */}}
    {{range .Keys}}
    <form method="post" action="/profile/dev-key" class="dk-form dk-key">
      <div class="dk-fact">
        <span class="dk-value">{{.Fingerprint}}</span>
        <span class="dk-comment">{{if .Comment}}{{.Comment}} - {{end}}{{$.T.devKeyAdded}} {{.Added.HTML}}</span>
      </div>
      <input type="hidden" name="action" value="remove">
      <input type="hidden" name="id" value="{{.ID}}">
      <button class="dk-clear" type="submit">{{$.T.passkeyRemove}}</button>
    </form>
    {{end}}
    <form method="post" action="/profile/dev-key" class="dk-form">
      {{if .Keys}}<span class="dk-label">{{.T.devKeyAnother}}</span>{{end}}
      <textarea name="key" rows="4" placeholder="ssh-ed25519 AAAA... you@laptop" required></textarea>
      <button type="submit">{{.T.devKeyAdd}}</button>
      <p class="dk-hint">{{.T.devKeyHint}}</p>
    </form>
    </div>
    {{/* The commands, in the order somebody runs them the first time, with
         THIS gateway's published address in them - the one Infra, Plug
         records, since the gateway cannot see what a NodePort or a
         LoadBalancer publishes. plug is not installed from a package
         manager: it comes FROM the gateway it plugs you into. The install
         command names the profile after the application (plug 2.22 and
         later), and keygen and pubkey pass that same name. */}}
    <div class="dk-steps">
      <p class="dk-hint">{{.T.devKeyNoPlug}}</p>
      <pre data-copy>ssh -p {{.PlugPort}} -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null get@{{.PlugHost}} install {{.PlugProfile}} | sh</pre>
      <p class="dk-hint">{{.T.devKeyWindows}}</p>
      <pre data-copy>ssh -n -p {{.PlugPort}} -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null get@{{.PlugHost}} install-windows | bash -s -- {{.PlugHost}} {{.PlugPort}} {{.PlugProfile}}</pre>
      <p class="dk-hint">{{.T.devKeyPair}}</p>
      <pre data-copy>plug keygen -p {{.PlugProfile}}
plug pubkey -p {{.PlugProfile}}</pre>
    </div>
    </div>
    </div>
    <p class="back"><a href="/profile/dev">{{.T.backToDeveloper}}</a></p>
`

// faviconSVG is the meerkat's head, the same drawing as the console's
// meerkat.svg. A favicon has no page around it, so its face follows the
// system's scheme by itself. Served on BOTH planes under /meerkat/.
const faviconSVG = `<svg viewBox="2 4 60 60" xmlns="http://www.w3.org/2000/svg" fill="none" stroke="#CB6B4A" stroke-width="5" stroke-linecap="round" stroke-linejoin="round" role="img" aria-label="Meerkat">
<style>.f{fill:#2E2C2A}@media (prefers-color-scheme:dark){.f{fill:#F0E2CB}}</style>
<circle cx="32" cy="34" r="24" fill="none"/>
<path fill="#CB6B4A" d="M14 18C8 14 3 22 9 27M50 18C56 14 61 22 55 27"/>
<g class="f" stroke="none"><path d="M28.5 35c0 5.5-2 9-4.6 9-4.4 0-9.4-6.5-9.4-11.3 0-4.2 3.2-6.2 7.2-6.2 4.4 0 6.800 3.2 6.800 8.5ZM35.5 35c0 5.5 2 9 4.6 9 4.4 0 9.4-6.500 9.4-11.300 0-4.200-3.200-6.200-7.200-6.200-4.400 0-6.800 3.200-6.800 8.500Z"/><ellipse cx="32" cy="47" rx="4.2" ry="3.1"/></g>
</svg>`

// favicon serves the browser-tab icon: the integrator's, or Meerkat's.
//
// The cascade is favicon, then logo, then the sentinel - and the middle step
// is the one that matters. Nobody sets a favicon; everybody sets a logo. Left
// to a single explicit field, the sign-in page of someone else's application
// would wear our mark in the tab, which is the one place a white-label story
// falls apart in front of an end user.
//
// The ADMIN plane never enters the cascade: the console is Meerkat's own
// product and wears its own face, the same reason its theme is not the
// integrator's to restyle.
func (h *Handler) favicon(w http.ResponseWriter, _ *http.Request) {
	if !h.adminPlane {
		if _, brand, _ := h.chrome(); brand.icon != "" {
			if mediaType, raw, ok := decodeImageDataURI(brand.icon); ok {
				w.Header().Set("Content-Type", mediaType)
				// Short: an icon changed in the console must show up in the tab
				// while the admin is still looking at it, not tomorrow.
				w.Header().Set("Cache-Control", "public, max-age=60")
				_, _ = w.Write(raw)
				return
			}
		}
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write([]byte(faviconSVG))
}

// background serves the branding's background image (THEME-06) as bytes. Both
// planes answer, and both read the DATA plane's branding: the admin plane's own
// pages never reference it, but the console's preview iframes the specimen from
// there and must show the picture that will actually be served.
//
// It is an endpoint rather than a data URI in the page because this is the one
// asset of the flow that can weigh a megabyte: fetched once, cached, and out of
// the HTML of every sign-in.
func (h *Handler) background(w http.ResponseWriter, r *http.Request) {
	b := store.DefaultBranding()
	_ = h.st.GetSetting(r.Context(), store.SettingBranding, &b)
	h.serveBackground(w, r, b.Background.Image)
}

// backgroundDark serves the dark scheme's own picture; with Both on there is
// none of its own, so it answers the light one, which is what the CSS asks for.
func (h *Handler) backgroundDark(w http.ResponseWriter, r *http.Request) {
	b := store.DefaultBranding()
	_ = h.st.GetSetting(r.Context(), store.SettingBranding, &b)
	image := b.Background.ImageDark
	if b.Background.Both {
		image = b.Background.Image
	}
	h.serveBackground(w, r, image)
}

func (h *Handler) serveBackground(w http.ResponseWriter, r *http.Request, image string) {
	if image == "" {
		http.NotFound(w, r)
		return
	}
	mediaType, raw, ok := decodeImageDataURI(image)
	if !ok {
		http.NotFound(w, r)
		return
	}
	// The ETag turns every later page view into a 304: the image changes when
	// an admin replaces it, and until then a browser re-validates in a few
	// bytes instead of re-downloading a megabyte.
	etag := fmt.Sprintf(`"%08x"`, crc32.ChecksumIEEE(raw))
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "public, max-age=60")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", mediaType)
	_, _ = w.Write(raw)
}

// decodeImageDataURI splits a validated "data:<media-type>;base64,<payload>"
// into what an HTTP response needs. It re-checks rather than trusting the
// stored value: this writes bytes with a caller-influenced Content-Type, and
// the store's guarantee is one refactor away from being someone else's
// assumption.
func decodeImageDataURI(uri string) (mediaType string, raw []byte, ok bool) {
	const marker = ";base64,"
	head, payload, found := strings.Cut(uri, marker)
	if !found || !strings.HasPrefix(head, "data:image/") {
		return "", nil, false
	}
	mediaType = strings.TrimPrefix(head, "data:")
	if strings.ContainsAny(mediaType, "\r\n\"") {
		return "", nil, false
	}
	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil || len(raw) == 0 {
		return "", nil, false
	}
	return mediaType, raw, true
}

// profilePasswordBody is the dedicated self-service change-password page, reached
// by a link from the profile (mirrors /profile/mfa). It needs the CURRENT
// password; on success the handler redirects back to /profile.
const profilePasswordBody = `    <style>
      .pw-fields { display: grid; gap: 16px; }
      .pw-side .pw-rules { margin: 0; }
      /* Narrow, the columns go back to the order of the sign-in pages: what
         the new password must have comes under it, before it is confirmed -
         not after the button, where a column wrapped under would leave it. */
      form.pw-form { container-type: inline-size; }
      @container (max-width: 560px) {
        .pw-cols { display: grid; gap: 16px; }
        .pw-fields { display: contents; }
        .pw-fields > :nth-child(1) { order: 1; }
        .pw-fields > :nth-child(2) { order: 2; }
        .pw-side { order: 3; }
        .pw-fields > :nth-child(3) { order: 4; }
        .pw-fields > :nth-child(4) { order: 5; }
      }
    </style>
    <form method="post" action="/profile/password" class="pw-form">
      <h2 class="lead">{{.T.changePasswordLead}}</h2>
      {{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
      <div class="cols pw-cols">
        <div class="pw-fields">
          <label class="field">
            <span>{{.T.currentPassword}}</span>
            <input name="current" type="password" autocomplete="current-password" autofocus required>
          </label>
          <label class="field">
            <span>{{.T.newPassword}}</span>
            <input name="password" type="password" autocomplete="new-password" required>
          </label>
          <label class="field">
            <span>{{.T.confirmPassword}}</span>
            <input name="confirm" type="password" autocomplete="new-password" required>
          </label>
          <button type="submit">{{.T.changePassword}}</button>
        </div>
        <div class="pw-side">
` + pwRulesBlock + `        </div>
      </div>
    </form>
    <p class="back"><a href="/profile/security">{{.T.cancel}}</a></p>
`

// Handler serves the user-flow pages (login, select-tenant, logout). The two
// planes get different rules: the DATA plane runs the full flow - tenant
// selection (TENANT-03), working-hours enforcement (TENANT-04), resolved TTL
// (TENANT-05) - while the ADMIN plane stays a plain credentials check with the
// global TTL: operators are never locked out by application access windows,
// and the console needs no active tenant.
type Handler struct {
	st         *store.Store
	sm         *session.Manager
	adminPlane bool

	// Landing says, of a session that has just entered a tenant, whether the
	// page it asked for is served to that tenant, and failing that the first
	// UI route the tenant opens. The gateway answers (it is the one that
	// knows which route serves an address); nil keeps the page asked for.
	Landing func(r *http.Request, sess store.Session, next string) (served bool, home string)

	// Mailer sends outbound e-mail (confirmations, admin notifications). nil
	// behaves as "SMTP not configured"; main wires the real sender, tests a
	// recording fake.
	Mailer func(ctx context.Context, msg mail.Message) error
	// NotifyBadge is the notifications' count for a session (NOTIF-05), set by
	// main when the binary carries them: nil on the community image, where the
	// user button and the bar draw no badge.
	NotifyBadge func(ctx context.Context, sess store.Session) (NotifyBadge, bool)

	// Covers says whether a certificate placed on this handler's plane
	// carries a host name: the one test a mailed link's address has to pass
	// (mailcode.go). Nil: none does, and every such mail carries a code.
	Covers func(host string) bool
	// Proxied says whether a host name was declared, on this handler's
	// plane, as reached through a proxy that terminates TLS in front of the
	// gateway: the operator vouching for a name no certificate here carries.
	// A mailed link may point at it without the request having come over
	// the gateway's own TLS (mailcode.go). Nil: no name is.
	Proxied func(host string) bool

	// regLimit throttles the unauthenticated registration writes per IP.
	regLimit *rateLimiter

	// pending is the work a request starts and does not wait for - the
	// failed sign-ins notice (accountguard.go), sent off the request so its
	// relay's latency cannot tell a real account from an unknown name. Tests
	// wait on it; nothing else needs to.
	pending sync.WaitGroup

	themeMu     sync.Mutex
	themeCache  template.CSS
	brandCache  brandView
	layoutCache store.PageLayout
	themeReadAt time.Time
	langsCache  []string
	langsReadAt time.Time
	// schemeCache is the imposed light/dark, cached beside the theme (same 5s
	// staleness budget) - it is read on every flow page.
	schemeCache  string
	schemeReadAt time.Time
	// pwCache is the password policy (AUTH-10), read on every page that shows
	// a password field and on every password that is submitted.
	pwCache    store.PasswordPolicy
	pwReadAt   time.Time
	pwCacheSet bool

	// hub is the live channel to the served pages (/meerkat/events). Built
	// here even on the admin plane, where nothing mounts it: a nil hub would
	// buy a nil check on every publisher for the sake of one allocation.
	hub *events.Hub

	// served is what a developer's machine is answering for (DEV-11), read for
	// the pages that have to say so. Nil when nothing can write to it - the
	// community image, or a test - and every reader treats that as "nothing".
	served *devtunnel.Registry

	// pages is the mux this handler's pages are mounted on, when it is one:
	// asked whether a path is one of them (profileapps.go), since a page the
	// handler draws itself is never an application to go back to.
	pages *http.ServeMux
}

// WatchServed hands the handler the registry the developer tunnel fills. Set
// once, at startup; nil is a perfectly good answer and means the pages show
// nothing, which is the community image's whole behaviour here.
func (h *Handler) WatchServed(r *devtunnel.Registry) { h.served = r }

// New builds the data-plane auth handler (full flow).
func New(st *store.Store, sm *session.Manager) *Handler {
	return &Handler{st: st, sm: sm, regLimit: newRateLimiter(st), hub: events.NewHub()}
}

// NewAdmin builds the admin-plane auth handler (credentials only).
func NewAdmin(st *store.Store, sm *session.Manager) *Handler {
	return &Handler{st: st, sm: sm, adminPlane: true, regLimit: newRateLimiter(st), hub: events.NewHub()}
}

// brandView is the branding as the templates consume it (THEME-02). LogoURL
// is template.URL because a validated data: URI must survive html/template's
// URL filter - store.SanitizeBranding is the gatekeeper.
type brandView struct {
	AppName string
	Tagline string
	LogoURL template.URL
	// LogoSize is the class the mark wears - "" (normal), "large", "xlarge".
	// The store sanitizes it to one of the three, which is what lets it be
	// written straight into a class attribute.
	LogoSize string
	// Meerkat marks the ADMIN plane's built-in identity: the sentinel mark and
	// its pulse are Meerkat lore - an integrator's app gets a neutral
	// placeholder and no animation.
	Meerkat bool
	// Edition is "EE" or "CE" on the admin plane's sign-in, beside the
	// wordmark: which image answered, before anybody signs in. Empty on the
	// data plane, whose pages are the integrator's application.
	Edition string
	// BackgroundCSS is the page layer carrying the branding's background image
	// (THEME-06), or "" when there is none. Like the favicon, the image itself
	// is fetched from an endpoint - only the rule that points at it rides in
	// the page.
	BackgroundCSS template.CSS
	// HasBackground drops the dashed placeholder mark. That placeholder is a
	// note to the integrator - "a logo goes here" - and it is worth showing on a
	// page that has nothing else to look at. Over a picture it is just a dashed
	// square telling a visitor the page is unfinished, and the picture already
	// says whose application this is.
	HasBackground bool
	// Contact is the administrators' address (mailto: or http(s)), checked by
	// the store; "" offers nothing.
	Contact string
	// icon is the raw tab-icon data URI. It stays unexported and never reaches
	// a template: the pages link to /meerkat/favicon instead, so a 64 KiB
	// image is fetched once and cached rather than inlined in every page.
	icon string
}

// backgroundPath is where the flow pages fetch the branding background. Both
// planes answer it: the DATA plane because its pages wear it, the ADMIN plane
// because the console's theme preview iframes the specimen from there.
// backgroundDarkPath is the same for the dark scheme's own picture (THEME-06).
// faviconPath is that same arrangement for the tab icon: an ENDPOINT rather
// than a data URI in every page, so a 64 KiB image is fetched once and cached.
// The portal bar draws it from there too, which is why it is a name and not a
// literal in two files.
const (
	backgroundPath     = "/meerkat/background"
	backgroundDarkPath = "/meerkat/background-dark"
	faviconPath        = "/meerkat/favicon"
)

func toBrandView(b store.Branding) brandView {
	return brandView{
		AppName:       b.AppName,
		Tagline:       b.Tagline,
		LogoURL:       template.URL(b.Logo), //nolint:gosec // sanitized data URI
		LogoSize:      b.LogoSize,
		BackgroundCSS: template.CSS(b.Background.CSS(backgroundPath, backgroundDarkPath)), //nolint:gosec // store-sanitized enum + fixed URLs
		HasBackground: b.Background.Image != "" || b.Background.ImageDark != "",
		Contact:       b.Contact,
		icon:          b.TabIcon(),
	}
}

// chrome returns the flow pages' shared skin - ACTIVE theme CSS + branding +
// the arrangement - cached briefly so pages never pay reads per request and
// pick changes up within seconds. The layout rides the SAME cache: it is read
// on every single flow page, and one more setting must not become one more
// SQLite read per request.
func (h *Handler) chrome() (template.CSS, brandView, store.PageLayout) {
	// The ADMIN plane keeps Meerkat's own look: the console is a product, not
	// the integrator's application - the theme editor only ever restyles the
	// DATA plane's flow pages (:8080). Its own sign-in page is centered, the
	// arrangement it has always had.
	if h.adminPlane {
		brand := toBrandView(store.MeerkatBranding())
		brand.Meerkat = true
		brand.Edition = "CE"
		if edition.Enterprise {
			brand.Edition = "EE"
		}
		return template.CSS(store.DefaultTheme().CSS()), brand, store.DefaultPageLayout() //nolint:gosec // built-in constants
	}
	h.themeMu.Lock()
	defer h.themeMu.Unlock()
	if time.Since(h.themeReadAt) < 5*time.Second && h.themeCache != "" {
		return h.themeCache, h.brandCache, h.layoutCache
	}
	t, err := h.st.GetActiveTheme(context.Background())
	if err != nil {
		t = store.DefaultTheme()
	}
	b := store.DefaultBranding()
	if err := h.st.GetSetting(context.Background(), store.SettingBranding, &b); err != nil {
		b = store.DefaultBranding()
	}
	l := store.DefaultPageLayout()
	if err := h.st.GetSetting(context.Background(), store.SettingPageLayout, &l); err != nil {
		l = store.DefaultPageLayout()
	}
	// A stored value this build cannot draw falls back rather than serving a
	// body class nothing dresses. Two ways to get there, and the second is now
	// the ordinary one: a name that no longer exists at all, or an arrangement
	// bought under the Enterprise image and read here by the community one,
	// which does not link ee/layouts. Both must degrade to centred - the page
	// says mk-split in its own markup, so a missing block is a broken page.
	if store.SanitizePageLayout(&l) != nil || !Known(l.Name) {
		l = store.DefaultPageLayout()
	}
	h.themeCache = template.CSS(t.CSS()) //nolint:gosec // store sanitizes hex-only tokens
	h.brandCache = toBrandView(b)
	h.layoutCache = l
	h.themeReadAt = time.Now()
	return h.themeCache, h.brandCache, h.layoutCache
}

// previewScheme keeps the two schemes a preview pane may force, and calls
// anything else "auto" - the specimen then follows the viewer's own preference,
// as it did before a scheme could be asked for.
func previewScheme(scheme string) string {
	if scheme == "dark" || scheme == "light" {
		return scheme
	}
	return "auto"
}

// WriteThemePreview renders the flow-page SPECIMEN (every element of the flow
// design system) with an arbitrary theme, one scheme forced - the console's
// theme editor iframes it twice, dark and light side by side. No session, no
// side effect.
func WriteThemePreview(
	w http.ResponseWriter, t store.Theme, b store.Branding, scheme string, l store.PageLayout, locale string,
) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = specimenPage.Execute(w, struct {
		flowChrome
		Next  string
		Error string
	}{flowChrome: previewChrome(t, b, scheme, l, locale)})
}

// fontNames are the families a preview declares the faces of.
func fontNames() []string {
	var out []string
	for _, f := range fonts.Families() {
		out = append(out, f.Family)
	}
	return out
}

// fontStacks is the stack of every family by name, plus the two system
// stacks a cleared slot goes back to ("" for text, "mono:" for code).
func fontStacks() map[string]string {
	m := map[string]string{
		"":      store.FontStack("", fonts.KindSans),
		"mono:": store.FontStack("", fonts.KindMono),
	}
	for _, f := range fonts.Families() {
		m[f.Family] = fonts.Stack(f.Family)
	}
	return m
}

// previewChrome is the chrome a preview wears: a theme that may be neither
// saved nor active, a forced scheme, and no request behind it. Shared by the
// specimen and the pages so the two can never drift into showing the same
// palette differently.
func previewChrome(t store.Theme, b store.Branding, scheme string, l store.PageLayout, locale string) flowChrome {
	// A language nobody has heard of falls back to English. One somebody ADDED
	// here is honoured even though the binary does not carry it: it stands on
	// English and wears its own wordings over the top, which is what makes a
	// language one can create in the console visible in the preview.
	lang := locale
	if lang == "" || !IsKnownLanguage(lang) {
		lang = "en"
	}
	// The forced scheme rides on Scheme below: the template emits the
	// color-scheme rule AND the body class from it, so adding the rule here too
	// would write it twice.
	// Every face the gateway ships, not only the theme's: the editor switches
	// a font over postMessage, and a face the page never declared would be a
	// font the frame cannot draw until it reloads.
	css := t.CSS()
	if i := strings.Index(css, ":root"); i >= 0 {
		css = fonts.FaceCSS(fontNames()...) + css[i:]
	}
	// A layout the caller asked for is shown even if it was never saved -
	// that is what choosing one in the console means. An unknown name falls
	// back rather than rendering a body class nothing dresses.
	if store.SanitizePageLayout(&l) != nil {
		l = store.DefaultPageLayout()
	}
	return flowChrome{
		ThemeCSS: template.CSS(css), //nolint:gosec // store sanitizes hex-only tokens
		Layout:   l,
		// The whole catalogue, so the Layout tab changes arrangement by
		// changing a class - see allLayoutsCSS.
		LayoutCSS: template.CSS(allLayoutsCSS()), //nolint:gosec // built-in blocks
		//nolint:gosec // a constant from ee/eval, never anyone's input
		EvalBanner: template.HTML(evalmark.Shown(evalmark.FlowBanner)),
		Preview:    true,
		// The arrangements the live listener may switch between - a name from
		// a message becomes a class only if it is one of these.
		LayoutNames: store.PageLayouts,
		// The stacks the live listener may set, by family: a name from a
		// message becomes a font-family only if it is one of these.
		FontStacks: fontStacks(),
		Brand:      toBrandView(b),
		Title:      "Theme preview - Meerkat",
		// The language the caller asked for, not English. Every page here is
		// translated, and a preview that always spoke English could show the
		// palette and never the TEXT - which is half of what a page looks
		// like, and all of what a translator needs to see.
		Lang: lang,
		Dir:  Dir(lang),
		// One language: the preview IS a language, chosen outside the page,
		// the same way each pane IS a scheme. A switcher inside it would offer
		// to change something the frame already decides.
		Langs: []string{lang},
		// The pane IS a scheme: pass the forced one through, so the body wears
		// the mk-scheme class a served page would - which is what picks the
		// per-scheme background. "auto" here left both panes on the light one.
		Scheme: previewScheme(scheme),
		// The preview shows what a visitor gets, mark included: a branding
		// screen that hid it would be showing a page nobody is served. Both
		// conditions, same as the real pages.
		PoweredBy: !b.HideMark || !edition.Enterprise,
		MarkText:  MarkText,
		MarkURL:   MarkURL,
		T:         catalogue(lang),
	}
}

// Register mounts the auth endpoints on mux.
func (h *Handler) Register(raw Mux) {
	// Every write behind the cross-site guard, every page framed by its own
	// origin only (guard.go).
	mux := routes{mux: raw}
	if m, ok := raw.(*http.ServeMux); ok {
		h.pages = m
	}
	if !h.adminPlane {
		mux.HandleFunc("GET /select-tenant", h.showSelectTenant)
		mux.HandleFunc("POST /select-tenant", h.doSelectTenant)
		mux.HandleFunc("GET /select-group", h.showSelectGroup)
		mux.HandleFunc("POST /select-group", h.doSelectGroup)
		// Personal API tokens (AUTH-16) - the pages 404 while the policy is off.
		mux.HandleFunc("GET /profile/tokens", h.showTokens)
		mux.HandleFunc("POST /profile/tokens", h.doTokens)
		mux.HandleFunc("GET /plugged", h.showPlugged)
		mux.HandleFunc("POST /plugged", h.doPlugged)
		mux.HandleFunc("GET /profile/dev", h.showProfileDev)
		mux.HandleFunc("GET /profile/dev/key", h.showProfileDevKey)
		mux.HandleFunc("POST /profile/dev-key", h.doProfileDevKey)
		// Self-registration (AUTH-12) - the pages 404 while the policy is off.
		mux.HandleFunc("GET /register", h.showRegister)
		mux.HandleFunc("POST /register", h.doRegister)
		mux.HandleFunc("POST /register/captcha", h.doRegisterCaptcha)
		mux.HandleFunc("GET /confirm", h.doConfirm)
		mux.HandleFunc("POST /confirm/code", h.doConfirmCode)
		mux.HandleFunc("GET /account-pending", h.showAccountPending)
		// Signed in and refused anyway (RBAC-06), the third of the three
		// refusals that has something to say.
		mux.HandleFunc("GET /refused", h.showRefused)
		// Signing out from an application's own button (logout.go): a GET,
		// the only thing such a button can send. Not on the control plane,
		// which has no application behind it and keeps the POST alone.
		mux.HandleFunc("GET /logout", h.showLogout)
		// The injected <meerkat-user-button> web component (UI routes).
		h.registerUserButton(mux)
		// The browser half of the tracing (OBS-04): the bundle this gateway
		// serves itself, and the relay that keeps the collector private.
		h.registerTelemetry(mux)
		// The injected <meerkat-portal-nav> web component (PORTAL-01): the
		// navigation bar that, in portal mode, carries the button. Enterprise:
		// there only when ee/portal registered it.
		if portalBar != nil && portalBar.Serve != nil {
			portalBar.Serve(h, true, mux.HandleFunc)
		}
		// The live channel the served pages listen on (generic, not tied to
		// any one feature).
		h.registerEvents(mux)
		// Issue reports filed from the component's panel (ISSUE-01).
		h.registerIssues(mux)
	}
	if h.adminPlane {
		// Connecting an agent without a copied secret (MCP-07): the control
		// plane is its own authorisation server.
		h.registerOAuth(mux)
		// The portal editor's live preview (PORTAL-01): the console iframes a
		// page that renders the REAL bar in edit mode, so the SAME component is
		// the editor. Served here to stay same-origin with the console.
		if portalBar != nil && portalBar.Serve != nil {
			portalBar.Serve(h, false, mux.HandleFunc)
		}
		// And the links mode's: the account button's Applications submenu,
		// fed the catalogue being edited.
		h.registerLinksPreview(mux)
	}
	// The PROFILE lives on both planes. Whoever administers the gateway is a
	// user too: they need a passkey, a photo, a second factor and an address,
	// and there was nowhere in the console to set any of it - the pages that do
	// it already existed, on the other plane. What stays data-plane-only is
	// what only makes sense in front of an application: the apps menu, the
	// developer tooling, the personal API tokens.
	mux.HandleFunc("GET /profile", h.showProfile)
	mux.HandleFunc("POST /profile/avatar", h.doProfileAvatar)
	mux.HandleFunc("POST /profile/timezone", h.doProfileTimezone)
	mux.HandleFunc("POST /profile/currency", h.doProfileCurrency)
	mux.HandleFunc("POST /profile/email", h.doProfileEmail)
	mux.HandleFunc("POST /profile/email/code", h.doEmailChangeCode)
	mux.HandleFunc("POST /profile/emails", h.doProfileEmailAdd)
	mux.HandleFunc("POST /profile/emails/confirm", h.doProfileEmailConfirm)
	mux.HandleFunc("POST /profile/emails/code", h.doOtherEmailCode)
	mux.HandleFunc("POST /profile/emails/remove", h.doProfileEmailRemove)
	mux.HandleFunc("GET /confirm-address", h.doConfirmAddress)
	mux.HandleFunc("GET /profile/password", h.showProfilePassword)
	mux.HandleFunc("POST /profile/password", h.doProfilePassword)
	mux.HandleFunc("GET /profile/security", h.showProfileSecurity)
	// Connecting an authority to the account one is signed in as: no address to
	// match, no confirmation mail, both halves proved at the moment they are
	// joined (connect.go).
	mux.HandleFunc("GET /profile/passkeys", h.showPasskeys)
	mux.HandleFunc("GET /profile/authorities", h.showAuthorities)
	mux.HandleFunc("GET /profile/connect/{provider}", h.showConnect)
	// "Prove it is you" (stepup.go), for the signed in and the half signed in:
	// on both planes, like the profile and the sign-in steps it serves.
	mux.HandleFunc("GET /"+stepVerify, h.showStepUp)
	mux.HandleFunc("POST /"+stepVerify, h.doStepUp)
	mux.HandleFunc("POST /"+stepVerify+"/passkey/start", h.stepUpPasskeyStart)
	mux.HandleFunc("POST /"+stepVerify+"/passkey/finish", h.stepUpPasskeyFinish)
	mux.HandleFunc("GET /"+stepVerify+"/provider/{provider}", h.stepUpProvider)
	// The code that proves an account's address before an external sign-in
	// is joined to it (linkproof.go).
	mux.HandleFunc("GET /link-account", h.showLinkAccount)
	mux.HandleFunc("POST /link-account", h.doLinkAccount)
	mux.HandleFunc("POST /profile/disconnect/{provider}", h.doDisconnect)
	mux.HandleFunc("GET /profile/history", h.showProfileHistory)
	// The account's live sessions, each closable (AUTH-14, SEC-07).
	mux.HandleFunc("GET /profile/sessions", h.showProfileSessions)
	mux.HandleFunc("POST /profile/sessions", h.doProfileSessions)
	// The new address's confirmation (AUTH-22). Not under /profile: the link
	// may be opened in another browser, signed in or not.
	mux.HandleFunc("GET /confirm-email", h.doConfirmEmail)
	// Self-service second-factor management (MFA-01): enrol, renew, disable.
	mux.HandleFunc("GET /profile/mfa", h.showProfileMFA)
	mux.HandleFunc("POST /profile/mfa", h.doProfileMFA)
	// Passkeys (AUTH-15). The login pair goes with them: the sign-in page
	// offers the button on both planes, so both planes must answer it.
	mux.HandleFunc("POST /profile/passkeys/register/start", h.passkeyRegisterStart)
	mux.HandleFunc("POST /profile/passkeys/register/finish", h.passkeyRegisterFinish)
	mux.HandleFunc("POST /profile/passkeys/delete", h.passkeyDelete)
	mux.HandleFunc("POST /login/passkey/start", h.passkeyLoginStart)
	mux.HandleFunc("POST /login/passkey/finish", h.passkeyLoginFinish)
	// External authentication (AUTH-19): one pair per redirect authority.
	// Signing in with a mailed code (AUTH-16). Mounted on BOTH planes though
	// only the data plane ever opens it: the handlers refuse the control plane
	// themselves, and a path left unmounted here would be claimed by the
	// provider wildcard below - which would answer "unknown provider" to a
	// reader who asked for a page that does not exist. `code` is a reserved
	// authority id for the same reason (store.ReservedProviderIDs).
	mux.HandleFunc("GET /login/code", h.showEmailSignin)
	mux.HandleFunc("POST /login/code", h.doEmailSignin)
	mux.HandleFunc("POST /login/code/verify", h.doEmailSigninVerify)

	mux.HandleFunc("GET /login/{provider}", h.startExternal)
	mux.HandleFunc("GET /login/{provider}/callback", h.finishExternal)
	// SAML posts its answer here (AUTH-19), cross-site, so without our cookie:
	// relayed once from our own page, it comes back with it.
	mux.HandleFunc("POST /login/{provider}/callback", h.relayExternal)
	mux.HandleFunc("GET /login/{provider}/metadata", h.serviceMetadata)

	mux.HandleFunc("GET /update-password", h.showUpdatePassword)
	mux.HandleFunc("POST /update-password", h.doUpdatePassword)
	// Forgot password (AUTH-21) - both planes, like /update-password; the
	// pages 404 while no SMTP is configured.
	mux.HandleFunc("GET /forgot-password", h.showForgot)
	mux.HandleFunc("POST /forgot-password", h.doForgot)
	mux.HandleFunc("GET /reset-password", h.showReset)
	mux.HandleFunc("POST /reset-password", h.doReset)
	mux.HandleFunc("POST /reset-password/code", h.doResetCode)
	// The MFA login-flow steps live on both planes (like /update-password): a
	// challenge for the enrolled, forced enrolment when MFA is mandatory.
	mux.HandleFunc("GET /totp", h.showTOTP)
	mux.HandleFunc("POST /totp", h.doTOTP)
	mux.HandleFunc("POST /totp/email", h.sendMFAEmail)
	mux.HandleFunc("GET /totp-enroll", h.showTOTPEnroll)
	mux.HandleFunc("POST /totp-enroll", h.doTOTPEnroll)
	// Approving on the paired phone (MOBILE-06): Enterprise behind the
	// approver; the community image never sends anyone here.
	mux.HandleFunc("GET /"+stepPhone, h.showPhone)
	mux.HandleFunc("POST /"+stepPhone, h.doPhone)
	mux.HandleFunc("GET /"+stepPhone+"/events", h.phoneEvents)
	mux.HandleFunc("GET "+faviconPath, h.favicon)
	// The old path, kept because pages cached in a browser still ask for it.
	mux.HandleFunc("GET /meerkat/favicon.svg", h.favicon)
	// The typefaces the theme may choose (THEME-09), served by the gateway
	// itself on both planes: the console's preview reads them from the
	// admin plane, the flow pages from the data plane.
	mux.Handle("GET "+fonts.Prefix+"{file...}", fonts.Handler())
	mux.HandleFunc("GET "+backgroundPath, h.background)
	mux.HandleFunc("GET "+backgroundDarkPath, h.backgroundDark)
	mux.HandleFunc("GET /login", h.showLogin)
	mux.HandleFunc("POST /login", h.doLogin)
	// The picture code's refresh, once an account's sign-in asks for it
	// (accountguard.go).
	mux.HandleFunc("POST /login/captcha", h.doLoginCaptcha)
	mux.HandleFunc("POST /logout", h.doLogout)
}

func (h *Handler) showLogin(w http.ResponseWriter, r *http.Request) {
	h.render(w, r, r.URL.Query().Get("next"), "", http.StatusOK)
}

// localPasswordAllowed says whether one may still come in with a LOCAL
// password (AUTH-24). The accounts held here are an authority in the list, and
// disabling it is what makes the remaining authorities exclusive: while it
// answers, every local password is a door that bypasses them.
//
// The ADMIN PLANE always says yes, and that is deliberate. The console is what
// one repairs a broken authority with; putting it behind that same authority
// is how an installation becomes unrecoverable at the worst possible moment.
func (h *Handler) localPasswordAllowed(ctx context.Context) bool {
	return h.adminPlane || h.st.LocalSignInEnabled(ctx)
}

// credentialFormOpen says whether the username/password form is still of any
// use. It closes only when NOTHING can answer it: local accounts disabled and
// no directory to ask - the form is not only the local password's, it is also
// how a directory is queried.
func (h *Handler) credentialFormOpen(ctx context.Context) bool {
	return h.localPasswordAllowed(ctx) || h.hasDirectory(ctx)
}

// anyWayIn: is there a single mechanism left that could sign someone in here?
// Every authority off closes the form, the buttons AND the passkeys, and the
// page then has nothing to offer but a sentence.
func (h *Handler) anyWayIn(ctx context.Context) bool {
	return h.credentialFormOpen(ctx) || len(h.redirectProviders(ctx)) > 0 ||
		(h.passkeysOffered(ctx) && h.anyAuthorityEnabled(ctx))
}

// passkeysOffered: the gateway-wide policy (AUTH-15) governs the APPLICATION's
// users. The console is Meerkat's own door - like its dark theme and its one
// language, it does not take the integrator's settings - so an operator can
// always secure their own account with a key, whatever the application does
// with its own.
func (h *Handler) passkeysOffered(ctx context.Context) bool {
	return h.adminPlane || h.st.PasskeysAllowed(ctx)
}

func (h *Handler) doLogin(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	username := strings.TrimSpace(r.PostFormValue("username"))
	password := r.PostFormValue("password")
	next := r.PostFormValue("next")

	// Brute-force throttle (SEC-10): FAILED attempts per IP+account within
	// the configured window; a success forgives. Refusing BEFORE the bcrypt
	// keeps a blocked attacker from burning CPU too.
	pol := h.st.GetRateLimitPolicy(r.Context())
	window := 15 * time.Minute
	if d, err := store.ParseISODuration(pol.LoginWindow); err == nil && d > 0 {
		window = d
	}
	name := strings.ToLower(username)
	loginKey := "login|" + clientIP(r) + "|" + name
	if pol.LoginAttempts > 0 && h.regLimit.count(r.Context(), loginKey, window) >= pol.LoginAttempts {
		h.render(w, r, next, h.tr(r, "errTooManyAttempts"), http.StatusTooManyRequests)
		return
	}
	user, err := h.st.GetUserByUsername(r.Context(), username)
	found := err == nil
	typed := store.User{Username: username}
	if !found {
		user = typed
	}
	// Every refusal is a line of the security trail (AUD-01), with its real
	// reason - and the attempt that trips the throttle is one more, so the
	// trail says when an account started being hammered. The attempts refused
	// AFTER it write nothing: an attacker at a thousand tries a second must
	// not become a thousand rows a second.
	//
	// A failure counts twice: against this address and name, and against the
	// name alone from anywhere (accountguard.go). Past the second, the page
	// that answers asks for the picture code, with the name kept.
	fail := func(u store.User, reason string) {
		h.regLimit.hit(r.Context(), loginKey)
		h.security(r, secSigninRefused, u, reason)
		if pol.LoginAttempts > 0 && h.regLimit.count(r.Context(), loginKey, window) == pol.LoginAttempts {
			h.security(r, secSigninLocked, u, refusedThrottled)
		}
		if h.accountFailed(r, pol, window, name, user, found) {
			h.renderChallenged(w, r, next, h.tr(r, "errInvalidCreds"), username, http.StatusUnauthorized)
			return
		}
		h.render(w, r, next, h.tr(r, "errInvalidCreds"), http.StatusUnauthorized)
	}
	// success forgives both counters.
	success := func() {
		h.regLimit.reset(r.Context(), loginKey)
		h.accountForgive(r.Context(), name)
	}
	// The name collected too many failures: no password is even looked at
	// without the picture code, right or wrong, and the code is spent either
	// way. Before the hash, like the throttle above - for the processor, and
	// so a known name and an unknown one take the same path to the same
	// answer. The refusal says what is missing rather than "wrong password":
	// it is the same sentence for every name, so it tells nothing about the
	// account, and someone who typed the right password must not be told it
	// was wrong. Counted like a failure - which keeps the code asked for while
	// the hammering lasts - but not written to the trail: the crossing was,
	// and the bots that follow are not news.
	if h.accountChallenged(r.Context(), pol, window, name) {
		id := r.PostFormValue("captcha_id")
		if !h.checkCaptcha(r.Context(), id, r.PostFormValue("captcha")) {
			h.regLimit.hit(r.Context(), loginKey)
			h.accountFailed(r, pol, window, name, user, found)
			msg := h.tr(r, "errCaptchaNeeded")
			if id != "" {
				msg = h.tr(r, "errCaptcha")
			}
			h.renderChallenged(w, r, next, msg, username, http.StatusUnauthorized)
			return
		}
	}

	// Same code path and same message whether the user is unknown or the
	// password is wrong (SEC-09: no account enumeration). A directory may
	// still know this pair, so it gets asked before the refusal - and an
	// account that exists here only as an external identity carries no local
	// hash, which never matches.
	if !found {
		_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password)) // equalize timing
		if h.tryCredentialProviders(w, r, username, password, next) {
			success()
			return
		}
		fail(typed, refusedCredentials)
		return
	}
	// A password that is CORRECT but no longer accepted (AUTH-24) takes the
	// same path as a wrong one: the directories are still asked - someone whose
	// local and LDAP passwords match must come in through the directory - and
	// the refusal is worded identically, so nothing is enumerated.
	//
	// An account without a local password (external, passkey-only) still pays
	// for one comparison, against the dummy hash: skipping bcrypt answered in
	// a fraction of the time, and the stopwatch named the accounts that sign
	// in elsewhere.
	hash := []byte(user.PasswordHash)
	if len(hash) == 0 {
		hash = dummyHash
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(password)) != nil ||
		user.PasswordHash == "" ||
		!h.localPasswordAllowed(r.Context()) {
		if h.tryCredentialProviders(w, r, username, password, next) {
			success()
			return
		}
		fail(user, refusedCredentials)
		return
	}
	// A disabled account answers exactly like a bad password (SEC-09), and its
	// disabling takes effect immediately (SEC-07) since sessions resolve users.
	if !user.Enabled {
		fail(user, refusedDisabled)
		return
	}
	// Outside its validity window (RBAC-05). Told plainly, WITH the date, and
	// only to someone holding the correct password - the same line the
	// unconfirmed account below is on. A contractor whose access ended
	// yesterday needs the date, not a mystery: without it every expiry becomes
	// a support call to ask the one thing the page could have said.
	if why := user.ValidityReason(time.Now()); why != "" {
		key := "errAccessEnded"
		when := user.ValidUntil
		if time.Now().Unix() < user.ValidFrom {
			key, when = "errAccessNotOpen", user.ValidFrom
		}
		h.security(r, secSigninRefused, user, refusedValidity)
		h.render(w, r, next,
			fmt.Sprintf(h.tr(r, key), time.Unix(when, 0).UTC().Format(time.DateOnly)),
			http.StatusForbidden)
		return
	}
	// A password an administrator issued, never replaced by its owner, past
	// the policy's limit (CONSOLE-07). Told plainly and only to someone holding
	// it: they need to know whom to ask, and the password itself is proof
	// enough that they were meant to get in.
	if user.TemporaryPasswordExpired(h.passwordPolicy(r.Context()).TemporaryHours, time.Now()) {
		h.security(r, secSigninRefused, user, refusedTemporary)
		h.render(w, r, next, h.tr(r, "errTemporaryExpired"), http.StatusForbidden)
		return
	}
	success()
	// The password is proved: the one moment a weak hash can be made strong.
	h.rehashIfWeak(r, user, password)
	// A self-registered account stays unusable until its address is confirmed
	// (AUTH-12). Only revealed to someone holding the CORRECT password, and
	// the confirmation is re-sent (rate-limited) - the usual lost-mail rescue.
	if user.SelfRegistered && !user.EmailVerified {
		h.security(r, secSigninRefused, user, refusedUnconfirmed)
		switch {
		case h.registerAllow(r.Context(), clientIP(r)):
			h.mailConfirmation(w, r, &user)
		case h.linkOrigin(r) == "":
			// Throttled: nothing new is mailed, so the browser keeps the
			// binding the last code was mailed for.
			h.renderRegisterCode(w, r, "", http.StatusOK)
		default:
			writeFlow(w, registerSentPage, struct{ flowChrome }{h.flowData(r, "titleRegister")}, http.StatusOK)
		}
		return
	}

	h.continueAfterCredential(w, r, user, next, loginMethodPassword)
}

// continueAfterCredential runs the login flow once a credential has been
// proved - a password here, a mailed code in emailsignin.go. The steps are
// shared rather than copied: a door added later cannot forget the forced
// password change, the second factor, or the organisation.
func (h *Handler) continueAfterCredential(w http.ResponseWriter, r *http.Request, user store.User, next, method string) {
	// The destination is validated ONCE here (safeNext); it then rides on the
	// session, immutable by the client, through the rest of the flow.
	dest := safeNext(next)

	// AUTH-05 step 1: a temporary/expired password must be changed before
	// anything else - the session is issued with the step pending, and every
	// navigation is redirected to it until done (gateway + flow pages enforce).
	if user.MustChangePassword || h.passwordExpired(r.Context(), user) {
		h.issueAndGoPending(w, r, user, stepUpdatePassword, dest, method)
		return
	}

	// AUTH-05 step 2: the second factor. A fresh login issues the session stuck
	// on the MFA step; it is cleared once the code (or forced enrolment) passes.
	//
	// A mailed sign-in code does NOT stand in for it: the code and a password
	// reset travel the same channel, so skipping the factor here would hand
	// both halves to whoever holds the mailbox.
	step, err := h.nextStepAfterPassword(r.Context(), user.ID, trustTokenOf(r))
	if err != nil {
		slog.Error("MFA step decision failed", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if step != "" {
		h.issueAndGoPending(w, r, user, step, dest, method)
		return
	}

	h.resolveTenantAndGo(w, r, user, dest, next, method)
}

// resolveTenantAndGo issues the final session once the flow's earlier steps are
// clear: admin plane is done; on the data plane the active tenant is resolved
// 0/1/N (TENANT-03). method names how the user authenticated (history).
func (h *Handler) resolveTenantAndGo(w http.ResponseWriter, r *http.Request, user store.User, dest, next, method string) {
	if h.adminPlane {
		h.issueAndGo(w, r, user, "", dest, dest, method, 0)
		return
	}

	memberships, err := h.activeMemberships(r.Context(), user.ID)
	if err != nil {
		slog.Error("memberships lookup failed", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	switch len(memberships) {
	case 0:
		// Confirmed but nothing granted yet: land on the waiting room instead
		// of the data plane's catch-all (AUTH-12) - unless a precise
		// destination was asked for.
		if waitingRoom(user, 0) && dest == "/" {
			dest = "/account-pending"
		}
		inHours, until := h.hours(r.Context(), user.ID, "")
		if !inHours {
			h.securityIn(r, secSigninRefused, user, "", refusedHours)
			h.render(w, r, next, h.tr(r, "errOutsideHours"), http.StatusForbidden)
			return
		}
		h.issueAndGo(w, r, user, "", dest, dest, method, until)
	case 1:
		tid := memberships[0].TenantID
		inHours, until := h.hours(r.Context(), user.ID, tid)
		if !inHours {
			// A closed window is refused EXPLICITLY (TENANT-04) - unlike bad
			// credentials, there is nothing to enumerate here.
			h.securityIn(r, secSigninRefused, user, tid, refusedHours)
			h.render(w, r, next, h.tr(r, "errOutsideHours"), http.StatusForbidden)
			return
		}
		h.issueAndGo(w, r, user, tid, dest, dest, method, until)
	default:
		// Which hours hold depends on the organisation chosen - a member may
		// have hours of its own - so the sign-in is refused only when every
		// one of them is closed; the chooser shows the closed ones.
		if _, anyOpen := h.tenantChoices(r.Context(), user.ID, memberships); !anyOpen {
			h.securityIn(r, secSigninRefused, user, "", refusedHours)
			h.render(w, r, next, h.tr(r, "errOutsideHours"), http.StatusForbidden)
			return
		}
		h.issueAndGo(w, r, user, "", dest, "/select-tenant", method, 0)
	}
}

// issueAndGo resolves the applicable TTL (membership -> tenant -> global,
// TENANT-05), issues the session carrying the post-login destination `next`, and
// redirects to `dest` (usually `next`, or the select-tenant step).
func (h *Handler) issueAndGo(w http.ResponseWriter, r *http.Request, user store.User, tenantID, next, dest, method string, hoursUntil int64) {
	ttl := 30 * time.Minute
	if iso, err := h.st.ResolveSessionTTL(r.Context(), user.ID, tenantID); err == nil {
		if d, err := store.ParseISODuration(iso); err == nil {
			ttl = d
		} else {
			slog.Warn("configured session TTL is invalid, using 30m", "ttl", iso, "err", err)
		}
	}
	// Exclusive group mode (RBAC-03): a lone group is stamped ON the fresh
	// session (the new cookie rides the response, not the request); several
	// groups land on the /select-group step after the redirect.
	groupID, groupChoice := h.groupForTenant(r.Context(), user.ID, tenantID)
	if groupChoice {
		dest = "/select-group"
	}
	if _, err := h.sm.IssueWithin(r.Context(), w, r, user.ID, tenantID, groupID, ttl, "", next, method, hoursUntil); err != nil {
		slog.Error("session issue failed", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if err := h.st.TouchLastConnection(r.Context(), user.ID); err != nil {
		slog.Warn("last connection stamp failed", "user", user.Username, "err", err)
	}
	// The language and the colour scheme follow the PERSON to a browser that
	// never knew them. The cookies are what every page reads, and until this
	// sign-in they held whatever this machine happened to say - now they hold
	// what they chose, wherever they chose it. Signing in is the moment we
	// learn who is asking, and the only moment the account may speak louder
	// than the browser.
	//
	// An account that chose NOTHING says nothing: the cookie of this machine
	// stays as it is, and a scheme left at "follow the system" does not travel
	// as a decision to un-choose.
	if user.Locale != "" {
		http.SetCookie(w, &http.Cookie{
			Name: langCookie, Value: user.Locale, Path: "/", Secure: filters.Secure(r),
			MaxAge: int((365 * 24 * time.Hour).Seconds()), SameSite: http.SameSiteLaxMode,
		})
	}
	if user.Scheme != "" {
		http.SetCookie(w, &http.Cookie{
			Name: schemeCookie, Value: user.Scheme, Path: "/", Secure: filters.Secure(r),
			MaxAge: int((365 * 24 * time.Hour).Seconds()), SameSite: http.SameSiteLaxMode,
		})
	}
	// The session is issued: THIS is a completed sign-in (a refused window or
	// a failed issue above never lands in the history).
	h.recordLogin(w, r, user.ID, tenantID, method)
	// The halt (DEV-11). There are two terminals for a sign-in - this one for a
	// session with no step to answer, finishFlow for one that answered some -
	// and both go through it, or half the logins would never see it.
	//
	// It comes LAST, after the tenant and the group: what it shows is what
	// this session may open, and that is not known before them. A sign-in
	// that still owes one of those choices owes the halt after it (oweHalt).
	if dest != next {
		h.oweHalt(w, r)
		http.Redirect(w, r, dest, http.StatusSeeOther)
		return
	}
	if len(h.servedNames()) > 0 {
		http.Redirect(w, r, haltURL(next), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, dest, http.StatusSeeOther)
}

// haltCookie says a sign-in under way still owes the halt: set when the
// session is issued with the tenant or the group yet to choose, read where
// the last of those choices ends. A cookie and not a field of the session: it
// is about this browser's sign-in, lives ten minutes, and a switch of tenant
// from the user button later must not find it.
const haltCookie = "meerkat_halt"

func haltURL(next string) string {
	return "/plugged?next=" + url.QueryEscape(safeNext(next))
}

// oweHalt notes that the sign-in ends on the halt, when something is served.
// Added to the request too: the step that ends the sign-in may run in this
// very request.
func (h *Handler) oweHalt(w http.ResponseWriter, r *http.Request) {
	if len(h.servedNames()) == 0 {
		return
	}
	c := &http.Cookie{Name: haltCookie, Value: "1", Path: "/", MaxAge: 600, HttpOnly: true,
		Secure: filters.Secure(r), SameSite: http.SameSiteLaxMode}
	http.SetCookie(w, c)
	r.AddCookie(c)
}

// arrive ends a sign-in's last choice: on the halt when it is owed, at the
// destination otherwise. A later switch of tenant or group goes through the
// same handlers and owes nothing.
func (h *Handler) arrive(w http.ResponseWriter, r *http.Request, next string) {
	if c, err := r.Cookie(haltCookie); err == nil && c.Value == "1" {
		http.SetCookie(w, &http.Cookie{Name: haltCookie, Path: "/", MaxAge: -1, HttpOnly: true,
			Secure: filters.Secure(r), SameSite: http.SameSiteLaxMode})
		http.Redirect(w, r, haltURL(next), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

// AUTH-05 login-flow step slugs, in order: a forced password change, then the
// second factor (a challenge for an enrolled user, or forced enrolment when MFA
// is mandatory and the user has none), then tenant/group selection.
const (
	stepUpdatePassword = "update-password"
	stepTOTP           = "totp"        // enrolled: enter a code
	stepTOTPEnroll     = "totp-enroll" // required but not enrolled: set it up now
)

// nextStepAfterPassword decides which second-factor step (if any) a user owes
// once their password is accepted (MFA-01/04): an enrolled user is challenged,
// UNLESS this browser is trusted (MFA-03); a user with no factor is forced to
// enrol only when MFA is mandatory for them; otherwise "" - no step, proceed to
// tenant selection.
//
// A device that approves the account's sign-ins (MOBILE-06) is a factor like
// the code, and asked first: the page offers the code from there.
func (h *Handler) nextStepAfterPassword(ctx context.Context, userID, trustToken string) (string, error) {
	totp, err := h.st.GetUserTOTP(ctx, userID)
	if err != nil {
		return "", err
	}
	phone, err := phoneEnrolled(ctx, userID)
	if err != nil {
		return "", err
	}
	if totp.Enrolled || phone {
		if h.browserTrusted(ctx, userID, trustToken) {
			return "", nil
		}
		if phone {
			return stepPhone, nil
		}
		return stepTOTP, nil
	}
	required, err := h.st.MFARequiredForUser(ctx, userID)
	if err != nil {
		return "", err
	}
	if required {
		return stepTOTPEnroll, nil
	}
	// The phone WAS this account's second factor, and an administrator turned
	// its approval (or the app) off: an authenticator app takes its place at
	// once, required or not. Otherwise a policy change would quietly bring
	// the account down to its password alone (phonewithdrawn.go).
	withdrawn, err := h.phoneWithdrawn(ctx, userID)
	if err != nil {
		return "", err
	}
	if withdrawn {
		return stepTOTPEnroll, nil
	}
	return "", nil
}

// issueAndGoPending issues a session stuck on a login-flow step: the global
// TTL applies (the tenant is not known yet) and every navigation redirects to
// the step until it completes.
func (h *Handler) issueAndGoPending(w http.ResponseWriter, r *http.Request, user store.User, pending, next, method string) {
	ttl := 30 * time.Minute
	if iso, err := h.st.ResolveSessionTTL(r.Context(), user.ID, ""); err == nil {
		if d, err := store.ParseISODuration(iso); err == nil {
			ttl = d
		}
	}
	if _, err := h.sm.IssueWith(r.Context(), w, r, user.ID, "", "", ttl, pending, next, method); err != nil {
		slog.Error("session issue failed", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	// The destination now rides on the session - the step URL stays clean.
	http.Redirect(w, r, "/"+pending, http.StatusSeeOther)
}

// continueAfterStep resumes the flow once a step completed: on the data plane
// the tenant remains to be resolved (0/1/N - TENANT-03), on the admin plane we
// are done.
func (h *Handler) continueAfterStep(w http.ResponseWriter, r *http.Request, userID, next string) {
	if h.adminPlane {
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}
	memberships, err := h.activeMemberships(r.Context(), userID)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	switch len(memberships) {
	case 0:
		if next == "/" {
			if u, err := h.st.GetUserByID(r.Context(), userID); err == nil && waitingRoom(u, 0) {
				next = "/account-pending"
			}
		}
		inHours, until := h.hours(r.Context(), userID, "")
		if !inHours {
			h.securityOfIn(r, secSigninRefused, userID, "", refusedHours)
			h.render(w, r, next, h.tr(r, "errOutsideHours"), http.StatusForbidden)
			return
		}
		h.boundSession(w, r, until)
		h.arrive(w, r, next)
	case 1:
		inHours, until := h.hours(r.Context(), userID, memberships[0].TenantID)
		if !inHours {
			h.securityOfIn(r, secSigninRefused, userID, memberships[0].TenantID, refusedHours)
			h.render(w, r, next, h.tr(r, "errOutsideHours"), http.StatusForbidden)
			return
		}
		if err := h.sm.SetTenant(r.Context(), r, memberships[0].TenantID); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		h.boundSession(w, r, until)
		h.recordTenant(r, userID, "", memberships[0].TenantID)
		if h.applyGroupStep(r, userID, memberships[0].TenantID) {
			http.Redirect(w, r, "/select-group", http.StatusSeeOther)
			return
		}
		h.arrive(w, r, next)
	default:
		if _, anyOpen := h.tenantChoices(r.Context(), userID, memberships); !anyOpen {
			h.securityOfIn(r, secSigninRefused, userID, "", refusedHours)
			h.render(w, r, next, h.tr(r, "errOutsideHours"), http.StatusForbidden)
			return
		}
		http.Redirect(w, r, "/select-tenant", http.StatusSeeOther)
	}
}

type updatePasswordData struct {
	flowChrome
	Error string
}

// showUpdatePassword renders the forced password-change page (AUTH-05 step 1).
func (h *Handler) showUpdatePassword(w http.ResponseWriter, r *http.Request) {
	sess, err := h.browserSession(r)
	if err != nil {
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.String()), http.StatusSeeOther)
		return
	}
	if sess.Pending != stepUpdatePassword {
		// Not in the forced flow: nothing to do here. Self-service password
		// change (with the current password) belongs to the profile page.
		http.Redirect(w, r, safeNext(sess.Next), http.StatusSeeOther)
		return
	}
	h.renderUpdatePassword(w, r, "", http.StatusOK)
}

// doUpdatePassword replaces the password, clears the pending step and resumes
// the flow. The policy chantier (AUTH-10) will plug its validators here; until
// then a minimal length floor applies.
func (h *Handler) doUpdatePassword(w http.ResponseWriter, r *http.Request) {
	sess, err := h.browserSession(r)
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if sess.Pending != stepUpdatePassword {
		// Outside the forced step this endpoint would let a hijacked session
		// take the account over without knowing the current password - refuse.
		http.Error(w, "no password change is pending on this session", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	password := r.PostFormValue("password")
	confirm := r.PostFormValue("confirm")
	if !h.passwordPolicy(r.Context()).Accepts(password) {
		h.renderUpdatePassword(w, r, h.tr(r, "errPwPolicy"), http.StatusUnprocessableEntity)
		return
	}
	if password != confirm {
		h.renderUpdatePassword(w, r, h.tr(r, "errPwMismatch"), http.StatusUnprocessableEntity)
		return
	}
	// Without this, the step that exists BECAUSE a password expired would be
	// satisfied by typing that same password again.
	if u, err := h.st.GetUserByID(r.Context(), sess.UserID); err == nil &&
		h.passwordReused(r.Context(), u, password) {
		h.renderUpdatePassword(w, r, h.tr(r, "errPwReused"), http.StatusUnprocessableEntity)
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), passwordCost)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if err := h.st.SetUserPassword(r.Context(), sess.UserID, string(hash), false); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	h.securityOf(r, secPasswordChange, sess.UserID, "required")
	h.advanceAfterPassword(w, r, sess)
}

// advanceAfterPassword moves an existing session past the completed password
// step: onto the MFA step if the user owes one (AUTH-05 step 2), otherwise
// straight to tenant resolution.
func (h *Handler) advanceAfterPassword(w http.ResponseWriter, r *http.Request, sess store.Session) {
	step, err := h.nextStepAfterPassword(r.Context(), sess.UserID, trustTokenOf(r))
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if step != "" {
		if err := h.sm.SetPending(r.Context(), r, step); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/"+step, http.StatusSeeOther)
		return
	}
	h.finishFlow(w, r, sess)
}

// finishFlow clears the login-flow step and resumes tenant resolution - the
// terminal transition once every AUTH-05 step (password, MFA) is satisfied.
func (h *Handler) finishFlow(w http.ResponseWriter, r *http.Request, sess store.Session) {
	// A half sign-in that was joining an external identity to this account
	// (linkproof.go) and chose the code or the phone for its second factor:
	// the factor is given, the identity is joined now.
	if sess.Pending == stepTOTP || sess.Pending == stepPhone {
		if !h.joinWaitingLink(w, r, sess) {
			return
		}
	}
	if err := h.sm.ClearPending(r.Context(), r); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	// Both facts, not one: the FIRST factor rode across the steps on the
	// session, and the step just cleared says whether a second was answered.
	// Recording "password" for a sign-in that started at GitHub was not a
	// rounding error, it was the wrong door.
	method := sess.Method
	if method == "" {
		method = loginMethodPassword
	}
	switch sess.Pending {
	case stepTOTP, stepTOTPEnroll, stepVerify:
		method = withSecondFactor(method)
	case stepPhone:
		method = withPhone(method)
	}
	h.recordLogin(w, r, sess.UserID, sess.TenantID, method)
	// The session was issued pending, before the steps, and nothing stamped
	// it then: a first sign-in through a forced password change left the
	// account "never connected".
	if err := h.st.TouchLastConnection(r.Context(), sess.UserID); err != nil {
		slog.Warn("last connection stamp failed", "user", sess.UserID, "err", err)
	}
	// The halt (DEV-11), when a developer's machine is answering for something:
	// one screen, read once, before starting. AFTER the login is recorded, so
	// walking past it cannot lose the record - and it is walkable past on
	// purpose, being a notice and not a gate. Owed here, shown once the tenant
	// and the group are known: it lists what this session may open.
	h.oweHalt(w, r)
	h.continueAfterStep(w, r, sess.UserID, safeNext(sess.Next))
}

func (h *Handler) renderUpdatePassword(w http.ResponseWriter, r *http.Request, errMsg string, status int) {
	writeFlow(w, updatePasswordPage, updatePasswordData{
		flowChrome: h.withPasswordRules(r.Context(), h.flowData(r, "titleUpdatePassword")),
		Error:      errMsg}, status)
}

// profileData is the self-service profile page's model (the "Moi" scope). Each
// action (password, two-factor) is its own dedicated page reached by a link -
// nothing is edited inline here.
type profileData struct {
	flowChrome
	Avatar template.URL
	Error  string
	// Notice is news that is not an error: a confirmation on its way, an
	// address just confirmed.
	Notice     string
	Initials   string
	Username   string
	Fullname   string
	Email      string
	TenantName string
	// Timezone is the caller's own, editable from this page when TimezoneOn:
	// it is what every date an application shows them should be rendered in.
	// Empty when Infra > Model switched the preference off.
	Timezone   string
	TimezoneOn bool
	// Currency is the caller's ISO 4217 code, editable here when CurrencyOn
	// (store.AccountPreferences): what amounts are shown to them in.
	Currency   string
	CurrencyOn bool
	// CurrencyBrowser is what an account with no currency gets: the one this
	// browser's languages point to (store.CurrencyOfLanguages), named on the
	// "browser" option so the person sees the guess and can correct it.
	CurrencyBrowser string
	IsDev           bool
	// MobileApp offers the companion app's page (MOBILE-02): Enterprise, and
	// only while a format of the mobile portal is on.
	MobileApp bool
	// Apps is the one way back into the applications (profileapps.go): a
	// button, or a list. Nil on the admin plane, which has Console instead.
	Apps *appsControl
	// Console marks the ADMIN plane's copy of this page, which needs a way
	// back for the same reason the data plane's needs its apps menu: someone
	// who came here to add a passkey has finished, and the browser's back
	// button is not an answer a product gives.
	Console bool
	// OtherEmails are the other addresses the account is known by (AUTH-26),
	// each with whether the person confirmed it. MailReady says a confirmation
	// can be sent; CanAddEmail that the person may add one - a relay to prove
	// it with, and room left on the account.
	OtherEmails []store.OtherEmail
	MailReady   bool
	CanAddEmail bool
	// HasPassword asks for the current password before the address changes:
	// the address is where a reset lands, so changing it is changing a way
	// in, and a session alone - a borrowed laptop, a stolen cookie - must not
	// be enough (audit P0-03). An account born at an authority has no
	// password here to ask for; its new address is still proved by the mail.
	HasPassword bool
}

// profileSecurityData drives the Security page: second factor, password,
// passkeys.
type profileSecurityData struct {
	flowChrome
	Error       string
	MFAEnrolled bool
	MFARequired bool
	// HasPassword offers the password change: an account that only ever
	// signs in through an authority has no current password to give.
	HasPassword bool
	// PasskeysAllowed mirrors the gateway-wide policy: when off the whole
	// passkey section disappears (the ceremonies refuse server-side too).
	PasskeysAllowed bool
	Passkeys        []passkeyView
	// PhoneApproval offers the phones that approve sign-ins (MOBILE-06): the
	// administrator allowed it, and its page lives on the data plane.
	PhoneApproval bool
	// APITokens mirrors the gateway-wide personal-token policy (AUTH-16).
	APITokens bool
	// Authorities are the redirect authorities this person may connect their
	// account to, each already answered: connected, or not yet. The security
	// page only counts them - managing them is a page of its own, because a
	// list of connections squeezed between two other sections is a list
	// nobody sees.
	Authorities    []authorityLink
	ConnectedCount int
}

// authorityLink is one authority as the security page shows it.
type authorityLink struct {
	ID        string
	Name      string
	Connected bool
	// Sole says this is the only way into the account: disconnecting it would
	// lock someone out with their own click.
	Sole bool
}

// profileDevData drives the Developer hub AND its certificate sub-page (dev
// users only).
type profileDevData struct {
	flowChrome
	Error string
	// Keys are the developer's deposited public keys, one per workstation.
	Keys []devKeyRow
	// PlugOpen says the developer tunnel is switched on (Infra, Plug): the
	// key is offered only then, since a key for a door that does not exist is
	// a key nobody can use.
	PlugOpen bool
	// PlugHost and PlugPort are what the developer types, from the same
	// setting the console prints its commands with.
	PlugHost string
	PlugPort int
	// PlugProfile is the profile the install command creates and keygen and
	// pubkey name: the application's name, cut down (store.PlugProfile).
	PlugProfile string
}

// passkeyView is one profile row: name it, date it, revoke it.
type passkeyView struct {
	ID      string
	Label   string
	Created moment
	// Current marks the passkey THIS browser registered or last used.
	Current bool
}

// showProfile renders the logged-in user's profile (data plane). A pending login
// step must be finished first.
func (h *Handler) showProfile(w http.ResponseWriter, r *http.Request) {
	sess, err := h.browserSession(r)
	if err != nil {
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.String()), http.StatusSeeOther)
		return
	}
	if sess.Pending != "" {
		http.Redirect(w, r, "/"+sess.Pending, http.StatusSeeOther)
		return
	}
	h.renderProfile(w, r, sess, "", http.StatusOK)
}

// profilePasswordData drives the dedicated self-service change-password page.
type profilePasswordData struct {
	flowChrome
	Error string
}

// showProfilePassword renders the dedicated change-password page (reached by a
// link from the profile - the same pattern as /profile/mfa).
func (h *Handler) showProfilePassword(w http.ResponseWriter, r *http.Request) {
	sess, err := h.browserSession(r)
	if err != nil {
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.String()), http.StatusSeeOther)
		return
	}
	if sess.Pending != "" {
		http.Redirect(w, r, "/"+sess.Pending, http.StatusSeeOther)
		return
	}
	h.renderProfilePassword(w, r, "", http.StatusOK)
}

func (h *Handler) renderProfilePassword(w http.ResponseWriter, r *http.Request, errMsg string, status int) {
	writeFlow(w, profilePasswordPage, profilePasswordData{
		flowChrome: h.withPasswordRules(r.Context(), h.flowData(r, "titleChangePassword")),
		Error:      errMsg}, status)
}

// doProfilePassword is the SELF-SERVICE password change: it requires the current
// password (unlike the forced /update-password step). Errors re-render the
// dedicated page; success returns to the profile.
func (h *Handler) doProfilePassword(w http.ResponseWriter, r *http.Request) {
	sess, err := h.browserSession(r)
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if sess.Pending != "" {
		http.Redirect(w, r, "/"+sess.Pending, http.StatusSeeOther)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	u, err := h.st.GetUserByID(r.Context(), sess.UserID)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	current := r.PostFormValue("current")
	password := r.PostFormValue("password")
	confirm := r.PostFormValue("confirm")
	// The current password is checked under the same per-account counter as
	// the address change (doProfileEmail): a session somebody else holds must
	// not become a way to try passwords at leisure.
	key := "pwcheck|" + sess.UserID
	if h.regLimit.count(r.Context(), key, 15*time.Minute) >= 5 {
		h.renderProfilePassword(w, r, h.tr(r, "errTooManyAttempts"), http.StatusTooManyRequests)
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(current)) != nil {
		h.regLimit.hit(r.Context(), key)
		h.renderProfilePassword(w, r, h.tr(r, "errPwCurrentWrong"), http.StatusUnprocessableEntity)
		return
	}
	h.regLimit.reset(r.Context(), key)
	switch {
	case !h.passwordPolicy(r.Context()).Accepts(password):
		h.renderProfilePassword(w, r, h.tr(r, "errPwPolicy"), http.StatusUnprocessableEntity)
		return
	case password != confirm:
		h.renderProfilePassword(w, r, h.tr(r, "errPwMismatch"), http.StatusUnprocessableEntity)
		return
	case h.passwordReused(r.Context(), u, password):
		h.renderProfilePassword(w, r, h.tr(r, "errPwReused"), http.StatusUnprocessableEntity)
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), passwordCost)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if err := h.st.SetUserPassword(r.Context(), sess.UserID, string(hash), false); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	h.securityOf(r, secPasswordChange, sess.UserID, "")
	http.Redirect(w, r, "/profile", http.StatusSeeOther)
}

// doProfileAvatar uploads (or clears) the user's profile photo: read, type-
// sniffed, size-bounded, stored as a data URI (offline-first - served back
// inline, no file storage, no external request).
// doProfileEmail sets the caller's OWN address, from the profile.
//
// It exists because an account can perfectly well have none - seeded, created
// by an administrator in a hurry, or come from a directory that did not hand
// one over - and the address is what lets someone back in when they lose their
// password. Nobody should have to ask an administrator for that.
//
// Two refusals: an address that is not one, and an address another account
// already holds (it would make "reset the password of that address"
// ambiguous). The new value lands UNVERIFIED - it is a claim until something
// is delivered to it.
func (h *Handler) doProfileEmail(w http.ResponseWriter, r *http.Request) {
	sess, err := h.browserSession(r)
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if sess.Pending != "" {
		http.Redirect(w, r, "/"+sess.Pending, http.StatusSeeOther)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	email := strings.TrimSpace(r.PostFormValue("email"))
	if _, err := netmail.ParseAddress(email); err != nil {
		h.renderProfile(w, r, sess, h.tr(r, "errBadEmail"), http.StatusUnprocessableEntity)
		return
	}
	// The current password first, where the account has one (HasPassword).
	// Bounded like a sign-in: the same per-account counter, so a session
	// cannot be turned into a password oracle.
	if u, err := h.st.GetUserByID(r.Context(), sess.UserID); err == nil && u.PasswordHash != "" {
		key := "pwcheck|" + sess.UserID
		if h.regLimit.count(r.Context(), key, 15*time.Minute) >= 5 {
			h.renderProfile(w, r, sess, h.tr(r, "errTooManyAttempts"), http.StatusTooManyRequests)
			return
		}
		if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(r.PostFormValue("current"))) != nil {
			h.regLimit.hit(r.Context(), key)
			h.renderProfile(w, r, sess, h.tr(r, "errPwCurrentWrong"), http.StatusUnprocessableEntity)
			return
		}
		h.regLimit.reset(r.Context(), key)
	}
	if id, err := h.st.UserIDByAnyEmail(r.Context(), email); err == nil && id != sess.UserID {
		h.renderProfile(w, r, sess, h.tr(r, "errEmailTaken"), http.StatusConflict)
		return
	}
	// The address is where a password reset lands: changing it is changing a
	// way into the account. So, when a relay can carry a message, it does not
	// change here - a link goes to the NEW address, and the change is made
	// when that link comes back (AUTH-22). Otherwise a session somebody else
	// got hold of was enough to point the account's recovery at their own box.
	if h.st.GetSMTP(r.Context()).Configured() {
		origin, reqID := h.linkOrigin(r), ""
		if origin == "" {
			var err error
			if reqID, err = h.bindBrowser(w, r); err != nil {
				http.Error(w, "internal error", http.StatusInternalServerError)
				return
			}
		}
		if err := h.requestEmailChange(r, sess.UserID, email, origin, reqID); err != nil {
			slog.Error("address change mail failed", "user", sess.UserID, "err", err)
			h.renderProfile(w, r, sess, h.tr(r, "errBadEmail"), http.StatusBadGateway)
			return
		}
		h.securityOf(r, secEmailChangeAsked, sess.UserID, email)
		if origin == "" {
			h.renderEmailChangeCode(w, r, "", http.StatusOK)
			return
		}
		h.renderProfileNotice(w, r, sess, fmt.Sprintf(h.tr(r, "emailChangeSent"), email))
		return
	}
	// No relay: nothing could carry a confirmation, and refusing would leave
	// an account without a working address at all. Changed at once, as
	// before, and the trail keeps it.
	if err := h.st.SetUserEmail(r.Context(), sess.UserID, email); err != nil {
		h.renderProfile(w, r, sess, h.tr(r, "errBadEmail"), http.StatusInternalServerError)
		return
	}
	h.securityOf(r, secEmailChange, sess.UserID, email)
	http.Redirect(w, r, "/profile", http.StatusSeeOther)
}

// doProfileTimezone saves the caller's own timezone.
//
// The list the page offers comes from the browser (Intl.supportedValuesOf), so
// the server never ships a table of zones - it only has to agree that the name
// exists, which time.LoadLocation answers from the platform's own database.
// That also makes it the validation: an unknown name is refused rather than
// stored to fail later, at formatting time, on someone else's screen.
func (h *Handler) doProfileTimezone(w http.ResponseWriter, r *http.Request) {
	// A session still owing a step (the second factor) is not signed in yet.
	sess, ok := h.signedIn(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	if !h.st.AccountPreferences(r.Context()).Timezone {
		http.Error(w, "the time zone is switched off on this gateway (Infra > Model)", http.StatusForbidden)
		return
	}
	// Empty is "no choice": every screen then uses the browser's zone.
	tz := strings.TrimSpace(r.PostFormValue("timezone"))
	if _, err := time.LoadLocation(tz); tz != "" && err != nil {
		h.renderProfile(w, r, sess, h.tr(r, "errBadTimezone"), http.StatusBadRequest)
		return
	}
	if err := h.st.SetUserTimezone(r.Context(), sess.UserID, tz); err != nil {
		h.renderProfile(w, r, sess, h.tr(r, "errBadTimezone"), http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/profile", http.StatusSeeOther)
}

// doProfileCurrency saves the caller's own currency, when Infra > Model
// switches it on.
//
// The list the page offers comes from the browser (Intl.supportedValuesOf),
// like the zones; the server only has to agree that the code is ISO 4217.
func (h *Handler) doProfileCurrency(w http.ResponseWriter, r *http.Request) {
	// A session still owing a step (the second factor) is not signed in yet.
	sess, ok := h.signedIn(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	if !h.st.AccountPreferences(r.Context()).Currency {
		http.Error(w, "the currency is switched off on this gateway (Infra > Model)", http.StatusForbidden)
		return
	}
	// Empty is "no choice": the applications then use their own default.
	code := strings.TrimSpace(r.PostFormValue("currency"))
	if err := store.ValidCurrency(code); err != nil {
		h.renderProfile(w, r, sess, h.tr(r, "errBadCurrency"), http.StatusBadRequest)
		return
	}
	if err := h.st.SetUserCurrency(r.Context(), sess.UserID, code); err != nil {
		h.renderProfile(w, r, sess, h.tr(r, "errBadCurrency"), http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/profile", http.StatusSeeOther)
}

func (h *Handler) doProfileAvatar(w http.ResponseWriter, r *http.Request) {
	sess, err := h.browserSession(r)
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if sess.Pending != "" {
		http.Redirect(w, r, "/"+sess.Pending, http.StatusSeeOther)
		return
	}
	if err := r.ParseMultipartForm(512 << 10); err != nil {
		h.renderProfile(w, r, sess, h.tr(r, "errAvatarSize"), http.StatusRequestEntityTooLarge)
		return
	}
	if r.PostFormValue("step") == "clear" {
		if err := h.st.SetUserAvatar(r.Context(), sess.UserID, ""); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}
	file, _, err := r.FormFile("avatar")
	if err != nil {
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}
	defer func() { _ = file.Close() }()
	raw, err := io.ReadAll(io.LimitReader(file, 220_000+1))
	if err != nil || len(raw) > 220_000 {
		h.renderProfile(w, r, sess, h.tr(r, "errAvatarSize"), http.StatusRequestEntityTooLarge)
		return
	}
	var prefix string
	switch http.DetectContentType(raw) {
	case "image/png":
		prefix = "data:image/png;base64,"
	case "image/jpeg":
		prefix = "data:image/jpeg;base64,"
	case "image/webp":
		prefix = "data:image/webp;base64,"
	default:
		h.renderProfile(w, r, sess, h.tr(r, "errAvatarType"), http.StatusUnprocessableEntity)
		return
	}
	if err := h.st.SetUserAvatar(r.Context(), sess.UserID, prefix+base64.StdEncoding.EncodeToString(raw)); err != nil {
		h.renderProfile(w, r, sess, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	http.Redirect(w, r, "/profile", http.StatusSeeOther)
}

// doProfileDevKey stores or clears a DEVELOPER's public SSH key - the
// credential their plugged service will authenticate with (DEV-11). Devs only;
// the store validates the line.
func (h *Handler) doProfileDevKey(w http.ResponseWriter, r *http.Request) {
	sess, err := h.browserSession(r)
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if sess.Pending != "" {
		http.Redirect(w, r, "/"+sess.Pending, http.StatusSeeOther)
		return
	}
	u, err := h.st.GetUserByID(r.Context(), sess.UserID)
	if err != nil || !h.st.DevAllowed(r.Context(), u) {
		http.Error(w, "developer capability required", http.StatusForbidden)
		return
	}
	if !h.st.PlugAllowed(r.Context(), u) {
		http.Error(w, plugClosed, http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	// A key opens the developer tunnel: the trail names which, by its
	// fingerprint, and never the key itself.
	if r.PostFormValue("action") == "remove" {
		if k, ok, err := h.st.DeleteDevKey(r.Context(), sess.UserID, r.PostFormValue("id")); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		} else if ok {
			h.securityOf(r, secDevKeyRemove, sess.UserID, k.Fingerprint)
		}
		http.Redirect(w, r, "/profile/dev/key", http.StatusSeeOther)
		return
	}
	k, err := h.st.AddDevKey(r.Context(), sess.UserID, r.PostFormValue("key"))
	if errors.Is(err, store.ErrDevKeyTaken) {
		h.renderProfileDevKey(w, r, sess, h.tr(r, "errDevKeyTaken"), http.StatusConflict)
		return
	}
	if err != nil {
		h.renderProfileDevKey(w, r, sess, h.tr(r, "errBadKey"), http.StatusUnprocessableEntity)
		return
	}
	h.securityOf(r, secDevKeyAdd, sess.UserID, k.Fingerprint)
	http.Redirect(w, r, "/profile/dev/key", http.StatusSeeOther)
}

// devKeyRow is one deposited key, as the profile page lists it.
type devKeyRow struct {
	ID          string
	Fingerprint string
	Comment     string
	Added       moment
}

func (h *Handler) devKeyRows(r *http.Request, userID string) []devKeyRow {
	keys, err := h.st.ListDevKeys(r.Context(), userID)
	if err != nil {
		slog.Warn("dev keys list failed", "user", userID, "err", err)
		return nil
	}
	rows := make([]devKeyRow, 0, len(keys))
	loc := h.readerZone(r.Context(), userID)
	for _, k := range keys {
		fp, comment := devKeyView(k.Line)
		rows = append(rows, devKeyRow{ID: k.ID, Fingerprint: fp, Comment: comment,
			Added: dayOf(k.CreatedAt, loc)})
	}
	return rows
}

// devKeyView summarizes a stored key for the profile page: the fingerprint
// OpenSSH itself prints, so someone can compare it with `ssh-keygen -lf` and
// recognize their own, plus the comment that names the machine it came from.
//
// No expiry, and that absence is the design: a key is valid until it is
// removed, which is what makes removing it mean something.
func devKeyView(line string) (fingerprint, comment string) {
	key, comment, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil {
		return "", ""
	}
	return ssh.FingerprintSHA256(key), comment
}

func (h *Handler) renderProfile(w http.ResponseWriter, r *http.Request, sess store.Session, errMsg string, status int) {
	notice := ""
	if r.URL.Query().Get("email") == "confirmed" {
		notice = h.tr(r, "emailChanged")
	}
	h.renderProfileWith(w, r, sess, errMsg, notice, status)
}

// renderProfileNotice is the profile with news that is not an error.
func (h *Handler) renderProfileNotice(w http.ResponseWriter, r *http.Request, sess store.Session, notice string) {
	h.renderProfileWith(w, r, sess, "", notice, http.StatusOK)
}

func (h *Handler) renderProfileWith(w http.ResponseWriter, r *http.Request, sess store.Session, errMsg, notice string, status int) {
	data := profileData{flowChrome: h.flowData(r, "titleProfile"), Error: errMsg, Notice: notice}
	if avatar, err := h.st.GetUserAvatar(r.Context(), sess.UserID); err == nil {
		data.Avatar = template.URL(avatar) //nolint:gosec // SanitizeAvatar gates writes
	}
	if u, err := h.st.GetUserByID(r.Context(), sess.UserID); err == nil {
		data.Username = u.Username
		data.Fullname = u.Fullname
		data.Email = u.Email
		data.HasPassword = u.PasswordHash != ""
		data.OtherEmails = h.otherEmailsOf(r.Context(), u.ID)
		data.MailReady = h.mailRelayed(r.Context())
		data.CanAddEmail = data.MailReady && len(data.OtherEmails) < store.MaxOtherEmails
		data.Initials = initials(u)
		// A preference switched off is not offered, and its value stops
		// deciding anything.
		prefs := h.st.AccountPreferences(r.Context())
		if prefs.Timezone {
			data.Timezone = u.Timezone
		}
		data.TimezoneOn = prefs.Timezone
		data.Currency = u.Currency
		data.CurrencyOn = prefs.Currency
		data.CurrencyBrowser = store.CurrencyOfLanguages(r.Header.Get("Accept-Language"))
		// The developer tooling is about the APPLICATIONS: a certificate the
		// services authenticate, the UI test mode, the substitution plug uses.
		// None of it means anything from the console, and its pages are not
		// served there - so the entry would be a link to a 404.
		data.IsDev = !h.adminPlane && h.st.DevAllowed(r.Context(), u)
		// A pairing is made in a tenant: a session in none (root, or an
		// account not yet a member) has nothing for the app to show.
		data.MobileApp = !h.adminPlane && mobileProfile != nil && mobileProfile(r.Context()) &&
			h.st.SessionTenant(r.Context(), sess.UserID, sess.TenantID) != ""
	}
	// The organisation, only where there is a choice to speak of. A
	// single-organisation instance never names it anywhere else - the console
	// hides the notion entirely - so printing "Default" on the profile would
	// introduce a word the user meets nowhere else and can do nothing with.
	if sess.TenantID != "" && h.st.Tenancy(r.Context()) == store.TenancyMulti {
		if t, err := h.st.GetTenant(r.Context(), sess.TenantID); err == nil {
			data.TenantName = t.Name
		}
	}
	// The way back INTO the applications belongs to the plane that serves
	// them. The console has its own navigation.
	if !h.adminPlane {
		apps := h.profileApps(r, sess, data.Brand.AppName, data.T)
		data.Apps = &apps
	}
	data.Console = h.adminPlane
	writeFlow(w, profilePage, data, status)
}

// showProfileSecurity renders the Security page: MFA state, password link,
// passkeys.
func (h *Handler) showProfileSecurity(w http.ResponseWriter, r *http.Request) {
	sess, err := h.browserSession(r)
	if err != nil {
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.String()), http.StatusSeeOther)
		return
	}
	if sess.Pending != "" {
		http.Redirect(w, r, "/"+sess.Pending, http.StatusSeeOther)
		return
	}
	h.renderProfileSecurity(w, r, sess, "", http.StatusOK)
}

func (h *Handler) renderProfileSecurity(w http.ResponseWriter, r *http.Request, sess store.Session, errMsg string, status int) {
	data := profileSecurityData{flowChrome: h.flowData(r, "titleSecurity"), Error: errMsg}
	if u, err := h.st.GetUserByID(r.Context(), sess.UserID); err == nil {
		data.HasPassword = u.PasswordHash != ""
	}
	if totp, err := h.st.GetUserTOTP(r.Context(), sess.UserID); err == nil {
		data.MFAEnrolled = totp.Enrolled
	}
	data.MFARequired, _ = h.st.MFARequiredForUser(r.Context(), sess.UserID)
	data.PasskeysAllowed = h.passkeysOffered(r.Context())
	data.PhoneApproval = !h.adminPlane && phoneProfile != nil && phoneProfile(r.Context())
	// Personal tokens call the DATA plane's routes, and their pages live there:
	// offering the entry from the console would lead to a 404 and, worse, to
	// the belief that this is where control-plane tokens are made (they are
	// root-only, in Gateway / Access tokens).
	data.APITokens = !h.adminPlane && h.st.APITokensAllowed(r.Context())
	current := ""
	if c, err := r.Cookie(passkeyCookie); err == nil {
		current = c.Value
	}
	data.Authorities = h.authorityLinks(r, sess.UserID)
	for _, a := range data.Authorities {
		if a.Connected {
			data.ConnectedCount++
		}
	}
	if keys, err := h.st.ListPasskeys(r.Context(), sess.UserID); err == nil {
		loc := h.readerZone(r.Context(), sess.UserID)
		for _, k := range keys {
			data.Passkeys = append(data.Passkeys, passkeyView{
				ID: k.ID, Label: k.Label,
				Created: dayOf(k.CreatedAt, loc),
				Current: k.ID == current,
			})
		}
	}
	writeFlow(w, profileSecurityPage, data, status)
}

// showProfileDev renders the Developer page - dev capability required.
func (h *Handler) showProfileDev(w http.ResponseWriter, r *http.Request) {
	sess, err := h.browserSession(r)
	if err != nil {
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.String()), http.StatusSeeOther)
		return
	}
	if sess.Pending != "" {
		http.Redirect(w, r, "/"+sess.Pending, http.StatusSeeOther)
		return
	}
	u, err := h.st.GetUserByID(r.Context(), sess.UserID)
	if err != nil || !h.st.DevAllowed(r.Context(), u) {
		http.Error(w, "developer capability required", http.StatusForbidden)
		return
	}
	data := profileDevData{flowChrome: h.flowData(r, ""), PlugOpen: h.st.Plug(r.Context()).Enabled}
	data.Title = data.T["developer"] + " - Meerkat"
	data.Keys = h.devKeyRows(r, sess.UserID)
	writeFlow(w, profileDevPage, data, http.StatusOK)
}

// showProfileDevKey renders the key sub-page.
func (h *Handler) showProfileDevKey(w http.ResponseWriter, r *http.Request) {
	sess, err := h.browserSession(r)
	if err != nil {
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.String()), http.StatusSeeOther)
		return
	}
	if sess.Pending != "" {
		http.Redirect(w, r, "/"+sess.Pending, http.StatusSeeOther)
		return
	}
	u, err := h.st.GetUserByID(r.Context(), sess.UserID)
	if err != nil || !h.st.DevAllowed(r.Context(), u) {
		http.Error(w, "developer capability required", http.StatusForbidden)
		return
	}
	if !h.st.PlugAllowed(r.Context(), u) {
		http.Error(w, plugClosed, http.StatusForbidden)
		return
	}
	h.renderProfileDevKey(w, r, sess, "", http.StatusOK)
}

// plugClosed is what the key pages answer while the tunnel is off: said, so a
// bookmarked page does not read as a broken one.
const plugClosed = "the developer tunnel (plug) is not open on this gateway: an infrastructure administrator opens it under Infra, Plug"

func (h *Handler) renderProfileDevKey(w http.ResponseWriter, r *http.Request, sess store.Session, errMsg string, status int) {
	data := profileDevData{flowChrome: h.flowData(r, ""), Error: errMsg, PlugOpen: true}
	data.PlugHost, data.PlugPort, _ = devtunnel.Address(r.Context(), h.st.Plug(r.Context()))
	data.PlugProfile = h.st.PlugProfile(r.Context())
	data.Title = data.T["devKeysLead"] + " - Meerkat"
	data.Keys = h.devKeyRows(r, sess.UserID)
	writeFlow(w, profileDevKeyPage, data, status)
}

// initials builds a 1-2 letter avatar seed from the user's name (offline - no
// Gravatar).
func initials(u store.User) string {
	src := strings.TrimSpace(u.Fullname)
	if src == "" {
		src = u.Username
	}
	var out []rune
	for _, field := range strings.Fields(src) {
		if rs := []rune(field); len(rs) > 0 {
			out = append(out, unicode.ToUpper(rs[0]))
		}
		if len(out) >= 2 {
			break
		}
	}
	if len(out) == 0 {
		return "?"
	}
	return string(out)
}

// activeMemberships lists the tenants a user can actually enter: membership
// enabled AND tenant enabled.
func (h *Handler) activeMemberships(ctx context.Context, userID string) ([]store.UserTenant, error) {
	all, err := h.st.ListUserTenants(ctx, userID)
	if err != nil {
		return nil, err
	}
	active := all[:0]
	for _, t := range all {
		if t.Enabled {
			active = append(active, t)
		}
	}
	return active, nil
}

// hours answers for userID ENTERING tenantID (TENANT-04). In exclusive mode
// the group decides: a lone group is stamped right after, so its hours are
// the ones; with several, the person is let in when one of them is open, and
// the hours of the group they then choose bound the session (doSelectGroup).
func (h *Handler) hours(ctx context.Context, userID, tenantID string) (bool, int64) {
	gid, choice := h.groupForTenant(ctx, userID, tenantID)
	return h.hoursIn(ctx, userID, tenantID, gid, choice)
}

// hoursIn is hours once the group is decided: gid's hours, or with a choice
// still owed, open when one of the person's groups is.
func (h *Handler) hoursIn(ctx context.Context, userID, tenantID, gid string, choice bool) (bool, int64) {
	if !choice {
		return h.windowHours(ctx, userID, tenantID, gid)
	}
	groups, err := h.st.MemberGroups(ctx, tenantID, userID)
	if err != nil {
		return h.windowHours(ctx, userID, tenantID, "")
	}
	for _, g := range groups {
		if open, _ := h.windowHours(ctx, userID, tenantID, g.ID); open {
			return true, 0
		}
	}
	return false, 0
}

// windowHours evaluates the working-hours window that holds userID within
// tenantID and groupID (TENANT-04): the most precise one set, membership,
// group, account, organisation, gateway. It answers whether it is open and,
// when it is, until when - unix seconds, 0 when it never closes - which is
// where the session is made to end. A broken configuration (bad timezone)
// fails OPEN with a warning: a config mistake must not lock every user out.
func (h *Handler) windowHours(ctx context.Context, userID, tenantID, groupID string) (bool, int64) {
	// Enterprise (TENANT-04): the community image keeps the windows a
	// configuration brought over and enforces none of them.
	if !edition.Enterprise {
		return true, 0
	}
	ba, err := h.st.ResolveBusinessAccess(ctx, userID, tenantID, groupID)
	if err != nil {
		slog.Warn("business access resolution failed, allowing", "err", err)
		return true, 0
	}
	open, until, err := store.OpenBusinessAccess(ba, time.Now())
	if err != nil {
		slog.Warn("business access misconfigured, allowing", "err", err)
		return true, 0
	}
	if !open {
		return false, 0
	}
	if until.IsZero() {
		return true, 0
	}
	return true, until.Unix()
}

// tenantChoices are the organisations offered to choose from, each marked
// closed when its hours keep this person out right now (TENANT-04): shown,
// and not offered, rather than refused after the click.
func (h *Handler) tenantChoices(ctx context.Context, userID string, memberships []store.UserTenant) (choices []tenantChoice, anyOpen bool) {
	for _, m := range memberships {
		open, _ := h.hours(ctx, userID, m.TenantID)
		choices = append(choices, tenantChoice{UserTenant: m, Closed: !open})
		anyOpen = anyOpen || open
	}
	return choices, anyOpen
}

// boundSession ends the request's session when the hours it entered under
// close (TENANT-04). A failure is logged and lets the person in: the hours
// were checked, only the eviction at their end is lost.
func (h *Handler) boundSession(w http.ResponseWriter, r *http.Request, until int64) {
	if err := h.sm.SetHours(r.Context(), w, r, until); err != nil {
		slog.Warn("bounding the session by the working hours failed", "err", err)
	}
}

// tenantChoice is one organisation on the chooser.
type tenantChoice struct {
	store.UserTenant
	Closed bool
}

type selectTenantData struct {
	flowChrome
	Tenants []tenantChoice
	Error   string
	// Why says what sent someone here, when it was a refusal rather than a
	// sign-in: the page used to reappear with nothing on it, which is the one
	// thing a person cannot act on.
	Why string
}

// showSelectTenant lists the tenants the signed-in user may enter
// (TENANT-03). With one or none there is nothing to choose - pass through.
func (h *Handler) showSelectTenant(w http.ResponseWriter, r *http.Request) {
	sess, err := h.browserSession(r)
	if err != nil {
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.String()), http.StatusSeeOther)
		return
	}
	if sess.Pending != "" {
		http.Redirect(w, r, "/"+sess.Pending, http.StatusSeeOther)
		return
	}
	next := safeNext(sess.Next)
	memberships, err := h.activeMemberships(r.Context(), sess.UserID)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	switch len(memberships) {
	case 0:
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	case 1:
		// Nothing to choose - stamp the only tenant (hours-checked) and go.
		inHours, until := h.hours(r.Context(), sess.UserID, memberships[0].TenantID)
		if !inHours {
			h.securityOfIn(r, secSigninRefused, sess.UserID, memberships[0].TenantID, refusedHours)
			h.render(w, r, next, h.tr(r, "errOutsideHours"), http.StatusForbidden)
			return
		}
		if err := h.sm.SetTenant(r.Context(), r, memberships[0].TenantID); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		h.boundSession(w, r, until)
		h.securityOfIn(r, secSigninTenant, sess.UserID, memberships[0].TenantID, memberships[0].TenantName)
		h.recordTenant(r, sess.UserID, sess.TenantID, memberships[0].TenantID)
		if h.applyGroupStep(r, sess.UserID, memberships[0].TenantID) {
			next = "/select-group"
		}
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}
	h.renderSelect(w, r, sess.UserID, memberships, "", http.StatusOK, r.URL.Query().Get("why"))
}

// doSelectTenant records the choice on the session after checking the
// membership and the working-hours window of the chosen tenant.
func (h *Handler) doSelectTenant(w http.ResponseWriter, r *http.Request) {
	sess, err := h.browserSession(r)
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if sess.Pending != "" {
		http.Redirect(w, r, "/"+sess.Pending, http.StatusSeeOther)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	choice := r.PostFormValue("tenant")
	next := safeNext(sess.Next)
	// An in-session switch (the user button) carries the CURRENT page.
	if f := r.PostFormValue("next"); f != "" {
		next = safeNext(f)
	}
	memberships, err := h.activeMemberships(r.Context(), sess.UserID)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	var chosen *store.UserTenant
	for i := range memberships {
		if memberships[i].TenantID == choice {
			chosen = &memberships[i]
			break
		}
	}
	if chosen == nil {
		h.renderSelect(w, r, sess.UserID, memberships, h.tr(r, "errTenantForbidden"), http.StatusForbidden, "")
		return
	}
	inHours, until := h.hours(r.Context(), sess.UserID, chosen.TenantID)
	if !inHours {
		h.securityOfIn(r, secSigninRefused, sess.UserID, chosen.TenantID, refusedHours)
		h.renderSelect(w, r, sess.UserID, memberships,
			fmt.Sprintf(h.tr(r, "errTenantRefused"), chosen.TenantName), http.StatusForbidden, "")
		return
	}
	if err := h.sm.SetTenant(r.Context(), r, chosen.TenantID); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	h.boundSession(w, r, until)
	// Entering an organisation - at sign-in, or switching later - is a line
	// of its own, stamped with it: its administrators see who came in.
	h.securityOfIn(r, secSigninTenant, sess.UserID, chosen.TenantID, chosen.TenantName)
	h.recordTenant(r, sess.UserID, sess.TenantID, chosen.TenantID)
	// Groups are per tenant: the switch reset the active group; in exclusive
	// mode with several groups the user picks again for THIS tenant.
	if h.applyGroupStep(r, sess.UserID, chosen.TenantID) {
		http.Redirect(w, r, "/select-group?next="+url.QueryEscape(next), http.StatusSeeOther)
		return
	}
	// A switch from the user button carries the page the person was on, and
	// the tenant they chose may not open it: they are taken to one it does,
	// not back to a refusal.
	if h.Landing != nil {
		entered := sess
		entered.TenantID, entered.GroupID = chosen.TenantID, ""
		if served, home := h.Landing(r, entered, next); !served {
			// The portal's first entry when it has one for them: that is the
			// order somebody chose. A route outside the portal otherwise.
			if links := h.reachableLinks(r.Context(), entered); len(links) > 0 {
				next = links[0].Href
			} else if home != "" {
				next = home
			}
		}
	}
	h.arrive(w, r, next)
}

// renderSelect draws the chooser. why is the refusal that sent someone here
// ("" when they simply signed in): the page names it above the list, in their
// language, from a code the gateway put in the URL.
func (h *Handler) renderSelect(w http.ResponseWriter, r *http.Request, userID string, tenants []store.UserTenant, errMsg string, status int, why string) {
	choices, _ := h.tenantChoices(r.Context(), userID, tenants)
	data := selectTenantData{
		flowChrome: h.flowData(r, "titleChooseTenant"), Tenants: choices, Error: errMsg}
	switch why {
	case "tenant":
		data.Why = h.tr(r, "whyOtherTenant")
	case "roles":
		data.Why = h.tr(r, "whyRoles")
	case "user":
		data.Why = h.tr(r, "whyNamed")
	}
	writeFlow(w, selectTenantPage, data, status)
}

func (h *Handler) render(w http.ResponseWriter, r *http.Request, next, errMsg string, status int) {
	writeFlow(w, loginPage, h.loginView(r, next, errMsg), status)
}

// renderChallenged is the login page answering a sign-in for a name that
// collected too many failures (accountguard.go): the same page, the name kept,
// and a FRESH picture code - the one just answered, right or wrong, is spent.
func (h *Handler) renderChallenged(w http.ResponseWriter, r *http.Request, next, errMsg, username string, status int) {
	v := h.loginView(r, next, errMsg)
	v.Username = username
	id, img, err := h.newCaptcha(r.Context())
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	v.CaptchaID, v.CaptchaImg = id, img
	writeFlow(w, loginPage, v, status)
}

// loginView is the login page as the request's gateway offers it.
func (h *Handler) loginView(r *http.Request, next, errMsg string) loginView {
	return loginView{flowChrome: h.flowData(r, "titleSignIn"), Next: next, Error: errMsg,
		Public: h.publicLinks(r.Context()),
		// A passkey is a shortcut to an authority: with every one of them off,
		// it opens nothing, so it is not offered.
		Passkeys: h.passkeysOffered(r.Context()) && h.anyAuthorityEnabled(r.Context()),
		Register: h.selfRegisterOpen(r.Context()), Forgot: h.forgotOpen(r),
		SigninCode:  h.emailSigninOpen(r),
		Providers:   h.redirectProviders(r.Context()),
		Credentials: h.credentialFormOpen(r.Context()),
		Shut:        !h.anyWayIn(r.Context())}
}

// publicLink is one UI route reachable without signing in, offered on the
// login page under the form.
//
// Group is the container the module sits in, empty for a module of its own:
// the catalogue has two levels and a list of links shows both, the container
// as a heading over its modules. Head marks the first link of a run - under
// a container, or back at the top level after one - which is where a heading
// (or, coming back out, a break) is drawn. Said on the link rather than worked
// out by the templates, because two runs can carry the same label and the
// templates only see one link at a time.
type publicLink struct {
	Name  string
	Href  string
	Group string
	Head  bool
}

// catalogue resolves the portal catalogue into offerable links: the entries
// in the order somebody chose, each one an existing enabled UI route with a
// usable entry path, each one passing `grants`. A route turned off is left
// out here, where the bar greys it: a list of links has no greyed-out link.
//
// THE CATALOGUE SAYS WHAT EXISTS, THE ROUTE SAYS WHO SEES IT. Nothing here
// decides access: `grants` is the caller's own test, and an entry whose route
// refuses it is simply absent. Putting a rule in the catalogue would put a
// security decision in a display setting.
//
// In portal mode the answer is capped at ONE: once a bar is drawn on every UI
// page, the bar is the navigation, and a built-in page outside the
// applications only needs a way back in - the first entry the caller may open,
// which is also where a fresh sign-in lands.
func (h *Handler) catalogue(ctx context.Context, grants func(store.Route) bool) []publicLink {
	return h.catalogueAt(ctx, grants, routeEntryPath)
}

// catalogueAt is the catalogue with each link's address worked out by addr:
// the entry path everywhere a page only links within its own host, the full
// address on the profile, which follows a route to the host it answers on.
func (h *Handler) catalogueAt(ctx context.Context, grants func(store.Route) bool, addr func(store.Route) string) []publicLink {
	// The admin plane offers no application links at all: application routes
	// are a data-plane affair, and the console offers nothing anonymous.
	if h.adminPlane {
		return nil
	}
	cfg := h.st.Portal(ctx)
	if cfg.Mode == store.PortalModeNone || len(cfg.Entries) == 0 {
		return nil
	}
	routes, err := h.st.ListRoutes(ctx)
	if err != nil {
		return nil
	}
	byID := make(map[string]store.Route, len(routes))
	for _, rt := range routes {
		byID[rt.ID] = rt
	}
	// The modules in catalogue order: a module for itself, a container for
	// each of its own, which carry the container's label as their group. run
	// tells two containers apart, labels being free text.
	type module struct {
		routeID, label, group string
		run                   int
	}
	var modules []module
	for i, e := range cfg.Entries {
		if e.Disabled {
			continue
		}
		if !e.IsContainer() {
			modules = append(modules, module{routeID: e.RouteID, label: e.Label})
			continue
		}
		for _, c := range e.Children {
			if !c.Disabled {
				modules = append(modules, module{routeID: c.RouteID, label: c.Label, group: e.Label, run: i + 1})
			}
		}
	}
	var links []publicLink
	// The run of the last link KEPT: a heading goes over the first module of
	// a container the caller may open, not over one they will never see.
	last := 0
	for _, m := range modules {
		rt, ok := byID[m.routeID]
		// A route deleted after it entered the catalogue leaves a dangling id.
		// Skipped at read time rather than refused at write time: a deletion
		// elsewhere must not make this screen fail.
		if !ok || !rt.Enabled || !rt.IsUI || !grants(rt) {
			continue
		}
		href := addr(rt)
		if href == "" {
			continue
		}
		if cfg.Mode == store.PortalModePortal {
			// One way back in has no heading to sit under.
			links = append(links, publicLink{Name: EntryLabel(m.label, rt), Href: href})
			break
		}
		links = append(links, publicLink{Name: EntryLabel(m.label, rt), Href: href,
			Group: m.group, Head: m.run != last})
		last = m.run
	}
	return links
}

// publicLinks is the catalogue as an anonymous visitor may see it, offered on
// the login page under the form: only entries whose route has NO gateway gate
// at all, since a link that leads to a sign-in page is not an offer.
func (h *Handler) publicLinks(ctx context.Context) []publicLink {
	return h.catalogue(ctx, func(rt store.Route) bool { return rt.Access.Empty() })
}

// reachableLinks is the catalogue THIS session may open: the public entries,
// the authenticated ones, and the role-gated ones whose role the active tenant
// actually grants. This feeds the user button's Applications submenu and the
// refusal pages - the way back into the apps.
func (h *Handler) reachableLinks(ctx context.Context, sess store.Session) []publicLink {
	// The caller, to test each route's Access, in the tenant currently
	// active - offering a link that would land on the tenant chooser would be
	// offering a detour, not an application.
	caller := h.sessionCaller(ctx, sess)
	return h.catalogue(ctx, func(rt store.Route) bool { return rt.Access.Admits(caller) })
}

// AppLink is one application a session may open, for a page of the gateway
// that offers the way back into them.
type AppLink struct {
	Name  string `json:"name"`
	Href  string `json:"href"`
	Group string `json:"group,omitempty"`
}

// ReachableLinks is reachableLinks for a page outside this package (the
// developer docs): the applications this session may open, one alone
// included - the user button leaves a single one out, a way home does not.
func (h *Handler) ReachableLinks(ctx context.Context, sess store.Session) []AppLink {
	links := h.reachableLinks(ctx, sess)
	out := make([]AppLink, 0, len(links))
	for _, l := range links {
		out = append(out, AppLink{Name: l.Name, Href: l.Href, Group: l.Group})
	}
	return out
}

// routeEntryPath derives a clickable entry URL from the route's first path
// pattern: the literal prefix before any wildcard ("/demo/**" -> "/demo").
func routeEntryPath(rt store.Route) string { return rt.EntryPath() }

// dummyHash keeps the failure path constant-time-ish for unknown users.
var dummyHash = func() []byte {
	h, _ := bcrypt.GenerateFromPassword([]byte("meerkat-dummy"), passwordCost)
	return h
}()

// safeNext validates a post-login redirect target against open-redirect abuse:
// only a clean SAME-ORIGIN path is allowed (LocalPath), anything else
// collapses to "/".
func safeNext(next string) string {
	if !LocalPath(next) {
		return "/"
	}
	return next
}

// LocalPath says whether p is a path of this site and nothing else, safe to
// send a browser to. It rejects protocol-relative ("//host"), backslash tricks
// ("/\\host" - browsers fold "\" into "/"), control characters (a browser
// strips a tab or a newline before reading the address, so "/<tab>/host" is
// "//host" by then), and absolute URLs (scheme or host). Every way back a page
// is handed goes through it, so the rule is written once.
func LocalPath(p string) bool {
	if p == "" || p[0] != '/' || strings.HasPrefix(p, "//") {
		return false
	}
	for _, c := range p {
		if c == '\\' || c < 0x20 || c == 0x7f {
			return false
		}
	}
	if u, err := url.Parse(p); err != nil || u.IsAbs() || u.Host != "" || u.Scheme != "" {
		return false
	}
	return true
}

// SeedAdmin creates the first root account when no user exists. The password
// comes from MEERKAT_ADMIN_PASSWORD, or is generated and printed once - the
// proper first-start setup page (LIFE-01) will replace this.
func SeedAdmin(ctx context.Context, st *store.Store) error {
	n, err := st.CountUsers(ctx)
	if err != nil || n > 0 {
		return err
	}
	password := os.Getenv("MEERKAT_ADMIN_PASSWORD")
	generated := password == ""
	if generated {
		raw := make([]byte, 12)
		if _, err := rand.Read(raw); err != nil {
			return err
		}
		password = base64.RawURLEncoding.EncodeToString(raw)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), passwordCost)
	if err != nil {
		return err
	}
	if err := st.CreateUser(ctx, store.User{
		ID: "admin", Username: "admin", PasswordHash: string(hash),
		Fullname: "Administrator", Enabled: true, Root: true, EmailVerified: true,
		// A generated password is printed once - force a change at first login.
		MustChangePassword: generated,
	}); err != nil {
		return err
	}
	if generated {
		slog.Warn("first start: admin account created - change this password",
			"username", "admin", "password", password)
	} else {
		slog.Info("first start: admin account created from MEERKAT_ADMIN_PASSWORD", "username", "admin")
	}
	return nil
}

// pluggedData is the halt's model: what is served, and where the person was
// going.
type pluggedData struct {
	flowChrome
	Served []pluggedGroup
	Next   string
}

// pluggedGroup is one developer and everything they are serving. Grouped
// because that is how it reads: with four services plugged by one person, a
// flat list repeated their name four times and buried the only thing that
// varied.
type pluggedGroup struct {
	Who   string
	Names []string
}

// groupServed folds the served names by whoever is serving them, sorted on
// both levels so the same state renders the same way twice.
func groupServed(list []servedName) []pluggedGroup {
	byWho := map[string][]servedName{}
	for _, s := range list {
		byWho[s.Who] = append(byWho[s.Who], s)
	}
	out := make([]pluggedGroup, 0, len(byWho))
	for who, names := range byWho {
		sort.Slice(names, func(i, j int) bool { return names[i].Name < names[j].Name })
		g := pluggedGroup{Who: who}
		for _, n := range names {
			g.Names = append(g.Names, n.Name)
		}
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Who < out[j].Who })
	return out
}

// servedTo is what is served that THIS session may open: a served name is
// kept when an enabled route this session is admitted to has it as upstream.
// The halt is a page in the way, so it has to be about the person reading it;
// the strip on the pages, which says the same to everybody, is not filtered.
//
// An upstream written through a vault reference is not resolved here: such a
// route counts for every name, a notice too many being the lesser mistake.
func (h *Handler) servedTo(ctx context.Context, sess store.Session) []servedName {
	served := h.servedNames()
	if len(served) == 0 {
		return nil
	}
	routes, err := h.st.ListRoutes(ctx)
	if err != nil {
		return served
	}
	caller := h.sessionCaller(ctx, sess)
	reach, every := map[string]bool{}, false
	for _, rt := range routes {
		if !rt.Enabled || !rt.Access.Admits(caller) {
			continue
		}
		if strings.Contains(rt.Upstream, "$") {
			every = true
			break
		}
		if u, err := url.Parse(rt.Upstream); err == nil && u.Hostname() != "" {
			host := strings.ToLower(u.Hostname())
			reach[host] = true
			// A service is called by its name, with or without its namespace
			// and the cluster's domain after it.
			if label, _, cut := strings.Cut(host, "."); cut {
				reach[label] = true
			}
		}
	}
	if every {
		return served
	}
	out := make([]servedName, 0, len(served))
	for _, sv := range served {
		if reach[strings.ToLower(sv.Name)] {
			out = append(out, sv)
		}
	}
	return out
}

// showPlugged renders the halt. A session is required - this is the end of a
// sign-in - and an empty list sends the person straight on, because a page
// announcing nothing is worse than no page.
func (h *Handler) showPlugged(w http.ResponseWriter, r *http.Request) {
	sess, err := h.browserSession(r)
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if sess.Pending != "" {
		http.Redirect(w, r, "/"+sess.Pending, http.StatusSeeOther)
		return
	}
	served := h.servedTo(r.Context(), sess)
	next := safeNext(r.URL.Query().Get("next"))
	if len(served) == 0 {
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}
	writeFlow(w, pluggedPage, pluggedData{
		flowChrome: h.flowData(r, "titlePlugged"),
		Served:     groupServed(served),
		Next:       next,
	}, http.StatusOK)
}

// doPlugged leaves the halt for the destination.
func (h *Handler) doPlugged(w http.ResponseWriter, r *http.Request) {
	// A session still owing a step (the second factor) is not signed in yet.
	sess, ok := h.signedIn(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	next := safeNext(r.PostFormValue("next"))
	// The halt comes after the tenant and the group: there is nothing left to
	// resolve, and resolving again would ask for the tenant a second time.
	// A session that reached this page by hand before choosing one still goes
	// through the choice.
	if sess.TenantID != "" {
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}
	h.continueAfterStep(w, r, sess.UserID, next)
}
