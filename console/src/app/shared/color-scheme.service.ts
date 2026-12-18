import { Injectable, computed, signal } from '@angular/core';

export type SchemeChoice = 'system' | 'light' | 'dark';

// The key index.html reads before the first paint: the two have to agree.
const KEY = 'meerkat.console.scheme';

// Light or dark, for this browser.
//
// The theme writes every colour as light-dark(light, dark), so nothing is
// recomputed here: the only switch is the CSS color-scheme of <html>, and the
// browser resolves every token again in place. What is kept is the CHOICE,
// not the colour it came to: "system" has to go on following the system.
//
// Nothing chosen is the stylesheet's own value, dark: the console opens the
// way it always has.
@Injectable({ providedIn: 'root' })
export class ColorSchemeService {
  private readonly system =
    typeof matchMedia === 'undefined' ? null : matchMedia('(prefers-color-scheme: dark)');
  private readonly systemDark = signal(this.system?.matches ?? true);

  readonly choice = signal<SchemeChoice>(stored());

  // What is on screen: the choice, or what the system says when it is left to it.
  readonly dark = computed(() =>
    this.choice() === 'system' ? this.systemDark() : this.choice() === 'dark',
  );

  constructor() {
    this.system?.addEventListener('change', (e) => this.systemDark.set(e.matches));
    apply(this.choice());
  }

  choose(choice: SchemeChoice): void {
    this.choice.set(choice);
    try {
      localStorage.setItem(KEY, choice);
    } catch {
      // A browser that keeps nothing: the choice holds for this tab.
    }
    apply(choice);
  }
}

function stored(): SchemeChoice {
  try {
    const v = localStorage.getItem(KEY);
    return v === 'system' || v === 'light' ? v : 'dark';
  } catch {
    return 'dark';
  }
}

function apply(choice: SchemeChoice): void {
  if (typeof document === 'undefined') return;
  document.documentElement.style.colorScheme = choice === 'system' ? 'light dark' : choice;
}
