import { Component, computed, inject } from '@angular/core';
import { MatIconModule } from '@angular/material/icon';
import { MatTooltipModule } from '@angular/material/tooltip';
import { RailnavItemComponent } from '@softwarity/rail-nav';
import { ColorSchemeService, SchemeChoice } from './color-scheme.service';

// The rail's entry above the account: one icon with three states - the
// system's scheme, light, dark - and a click goes to the next. The icon is the
// choice in force, its label says it in words (under the icon when the rail is
// folded, beside it when it is open), and the tooltip says what the click does.
@Component({
  selector: 'app-scheme-switch',
  imports: [MatIconModule, MatTooltipModule, RailnavItemComponent],
  template: `
    <rail-nav-item
      [label]="current().label"
      [matTooltip]="current().then"
      matTooltipPosition="right"
      (click)="scheme.choose(current().next)"
    >
      <mat-icon>{{ current().icon }}</mat-icon>
    </rail-nav-item>
  `,
})
export class SchemeSwitchComponent {
  protected readonly scheme = inject(ColorSchemeService);

  // In the order a click goes through them.
  private readonly states: Record<SchemeChoice, { icon: string; label: string; next: SchemeChoice; then: string }> = {
    system: {
      icon: 'brightness_auto',
      label: $localize`:@@Scheme_system:System`,
      next: 'light',
      then: $localize`:@@Scheme_system_then:Follows the system. Click for light.`,
    },
    light: {
      icon: 'light_mode',
      label: $localize`:@@Scheme_light:Light`,
      next: 'dark',
      then: $localize`:@@Scheme_light_then:Light. Click for dark.`,
    },
    dark: {
      icon: 'dark_mode',
      label: $localize`:@@Scheme_dark:Dark`,
      next: 'system',
      then: $localize`:@@Scheme_dark_then:Dark. Click to follow the system.`,
    },
  };

  protected readonly current = computed(() => this.states[this.scheme.choice()]);
}
