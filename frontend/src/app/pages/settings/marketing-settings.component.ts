import { Component, DestroyRef, OnInit, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { MarketingSettings, MarketingSettingsService } from './marketing-settings.service';

type LoadState = 'loading' | 'ready' | 'error';
type SaveState = 'idle' | 'saving' | 'saved' | 'error';

/**
 * The promotional email switch on the Settings page (#370). Off unless the
 * person ticked the box at sign-up or turns it on here. It is separate from
 * job notifications, which this switch never changes.
 */
@Component({
  selector: 'app-marketing-settings',
  standalone: true,
  styles: [`
    :host { display: block; }
    .row { display: flex; align-items: center; justify-content: space-between; gap: var(--space-md); padding: var(--space-sm) 0; }
    .row-title { margin: 0; font-weight: 500; }
    .row-hint { margin: var(--space-3xs) 0 0; font-size: var(--type-sm); color: var(--color-muted); }
    .ctl { display: flex; align-items: center; gap: var(--space-xs); flex: none; }
    .state { width: 1.75rem; text-align: right; font-size: var(--type-sm); color: var(--color-ink-2); }
    .note { margin: var(--space-sm) 0 0; padding: var(--space-sm) var(--space-md); border-radius: var(--radius-control); background: var(--color-paper-3); font-size: var(--type-sm); color: var(--color-ink-2); }
    .status { margin: var(--space-sm) 0 0; min-height: 1.25rem; font-size: var(--type-sm); color: var(--color-ink-2); }
    .save-error { margin: var(--space-2xs) 0 0; font-size: var(--type-sm); font-weight: 500; color: var(--color-negative); }
    .inline { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-sm); margin-top: var(--space-sm); }
    .inline p { margin: 0; font-size: var(--type-sm); }
  `],
  template: `
    <section class="ui-card" aria-labelledby="marketing-heading" data-testid="marketing">
      <h2 id="marketing-heading" class="ui-card-title">Product news</h2>
      <p class="ui-card-sub">Optional. Emails about your own videos are separate and stay as they are above.</p>
      @switch (loadState()) {
        @case ('loading') {
          <p class="status" role="status">Loading your settings</p>
        }
        @case ('error') {
          <div role="alert" class="inline">
            <p>We couldn't load this setting.</p>
            <button type="button" (click)="fetch()" class="ui-btn ui-btn--secondary">Try again</button>
          </div>
        }
        @case ('ready') {
          @if (settings(); as s) {
            <div class="row">
              <div style="min-width: 0">
                <p id="marketing-label" class="row-title">Tips, new features and offers</p>
                <p id="marketing-hint" class="row-hint">Occasional emails from Indifferent. You can turn them off here or from any of those emails.</p>
              </div>
              <div class="ctl">
                <span class="state" aria-hidden="true">{{ s.subscribed ? 'On' : 'Off' }}</span>
                <button
                  type="button"
                  role="switch"
                  class="ui-switch"
                  data-testid="marketing-switch"
                  [attr.aria-checked]="s.subscribed"
                  aria-labelledby="marketing-label"
                  aria-describedby="marketing-hint"
                  [attr.aria-busy]="saveState() === 'saving'"
                  (click)="toggle()"
                ><span></span></button>
              </div>
            </div>
            @if (s.subscribed && !s.emailVerified) {
              <p class="note" role="note" data-testid="marketing-unverified">
                We will start once your email address is confirmed.
              </p>
            }
            <p class="status" role="status" aria-live="polite" data-testid="marketing-save-status">
              @switch (saveState()) {
                @case ('saving') { Saving }
                @case ('saved') { Saved. }
              }
            </p>
            @if (saveState() === 'error') {
              <p class="save-error" role="alert" data-testid="marketing-save-error">
                We couldn't save that change. Your setting was not changed. Try again.
              </p>
            }
          }
        }
      }
    </section>
  `,
})
export class MarketingSettingsComponent implements OnInit {
  private readonly service = inject(MarketingSettingsService);
  private readonly destroyRef = inject(DestroyRef);

  readonly loadState = signal<LoadState>('loading');
  readonly saveState = signal<SaveState>('idle');
  readonly settings = signal<MarketingSettings | null>(null);

  ngOnInit(): void {
    this.fetch();
  }

  fetch(): void {
    this.loadState.set('loading');
    this.service
      .load()
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: (s) => {
          this.settings.set(s);
          this.loadState.set('ready');
        },
        error: () => this.loadState.set('error'),
      });
  }

  toggle(): void {
    const before = this.settings();
    if (!before || this.saveState() === 'saving') return;
    this.settings.set({ ...before, subscribed: !before.subscribed });
    this.saveState.set('saving');
    this.service
      .save(!before.subscribed)
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: (saved) => {
          this.settings.set(saved);
          this.saveState.set('saved');
        },
        error: () => {
          // What is shown must be what is stored.
          this.settings.set(before);
          this.saveState.set('error');
        },
      });
  }
}
