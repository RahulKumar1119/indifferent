import { ChangeDetectionStrategy, Component, ElementRef, afterNextRender, computed, inject, signal, viewChild } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { HttpContext, HttpErrorResponse } from '@angular/common/http';
import { Router } from '@angular/router';
import { isPrerendering } from '../../../core/consent/consent-integrations';
import { ApiService } from '../../../core/services/api.service';
import { AuthService } from '../../../core/services/auth.service';
import { SUPPRESS_GLOBAL_ERROR } from '../../../core/interceptors/error.interceptor';
import { UserProfile } from '../../models/user-profile.model';
import { FEEDBACK_MAX_LENGTH, FeedbackService, FeedbackType, clientDetails } from './feedback.service';

type SendState = 'idle' | 'sending' | 'sent' | 'failed';

const TYPES: ReadonlyArray<{ value: FeedbackType; label: string }> = [
  { value: 'bug', label: 'Bug Report' },
  { value: 'feature', label: 'Feature Suggestion' },
  { value: 'tool', label: 'New Tool Request' },
  { value: 'other', label: 'Other' },
];

// A deliberately loose shape check. The API is the real validator.
const EMAIL_SHAPE = /^[^\s@,;<>()"]+@[^\s@,;<>()"]+\.[^\s@,;<>()"]+$/;

/**
 * The floating "Feedback" button and its form, on every page (public, tools and
 * signed-in). It is added once, in the root component. It is not in the
 * prerendered pages: it appears when the app runs in a browser.
 *
 * The form sends type, message and an optional reply address to POST /feedback.
 * Success is shown only after the API answers 200. Nothing is stored in the
 * browser, and the text is never logged.
 */
@Component({
  selector: 'app-feedback-widget',
  standalone: true,
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [FormsModule],
  styles: [`
    :host { display: contents; }
    .fab { position: fixed; z-index: 900; inset-block-end: var(--space-md); inset-inline-end: var(--space-md); box-shadow: 0 8px 24px -8px color-mix(in oklab, var(--color-ink) 50%, transparent); }
    .scrim { position: fixed; inset: 0; z-index: 1100; background: color-mix(in oklab, var(--color-paper) 55%, black); opacity: 0.8; }
    .wrap { position: fixed; inset: 0; z-index: 1101; display: flex; align-items: flex-end; justify-content: center; padding: var(--space-sm); pointer-events: none; }
    @media (min-width: 40rem) { .wrap { align-items: center; } }
    .sheet { pointer-events: auto; width: 100%; max-width: 32rem; max-height: 92dvh; overflow-y: auto; padding: var(--space-lg); background: var(--color-paper-2); color: var(--color-ink); border: 1px solid var(--color-rule); border-radius: var(--radius-surface); font-family: var(--font-body); box-shadow: 0 24px 60px rgb(0 0 0 / 0.35); }
    h2 { margin: 0; font-size: var(--type-lg); font-weight: 600; }
    .lede { margin: var(--space-2xs) 0 0; font-size: var(--type-sm); color: var(--color-ink-2); }
    .types { display: flex; flex-wrap: wrap; gap: var(--space-xs); margin: var(--space-md) 0 0; padding: 0; border: 0; }
    .types legend { padding: 0; margin-block-end: var(--space-xs); }
    .chip { display: inline-flex; align-items: center; min-height: var(--control-height); padding: 0 var(--space-md); border: 1px solid var(--color-muted); border-radius: var(--radius-pill); font: 500 var(--type-sm)/1.2 var(--font-body); cursor: pointer; color: var(--color-ink-2); }
    .chip:hover { border-color: var(--color-ink-2); }
    .chip input { position: absolute; opacity: 0; pointer-events: none; }
    .chip.on { background: var(--color-accent); color: var(--color-accent-ink); border-color: var(--color-accent); }
    .chip:has(input:focus-visible) { outline: 2px solid var(--color-focus); outline-offset: 2px; }
    textarea.ui-field { min-height: 9rem; resize: vertical; }
    .row { display: flex; justify-content: space-between; gap: var(--space-sm); margin-block-start: var(--space-3xs, 4px); }
    .field { margin-block-start: var(--space-md); }
    .count.over { color: var(--color-negative); }
    .problem { margin: var(--space-sm) 0 0; font-size: var(--type-sm); color: var(--color-negative); }
    .actions { display: flex; flex-wrap: wrap; gap: var(--space-xs); justify-content: flex-end; margin-block-start: var(--space-lg); }
    .trap { position: absolute; inset-inline-start: -10000px; width: 1px; height: 1px; overflow: hidden; }
    .done { text-align: center; padding-block: var(--space-md); }
  `],
  template: `
    @if (ready()) {
      <button #fab type="button" class="fab ui-btn ui-btn--primary" aria-haspopup="dialog" [attr.aria-expanded]="open()" (click)="show()">
        <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M7.9 20A9 9 0 1 0 4 16.1L2 22Z"/></svg>
        Feedback
      </button>

      @if (open()) {
        <div class="scrim" (click)="hide()" aria-hidden="true"></div>
        <div class="wrap" (keydown)="onKeydown($event)">
          <div #sheet class="sheet" role="dialog" aria-modal="true" aria-labelledby="fb-title" aria-describedby="fb-lede">
            @if (state() === 'sent') {
              <div class="done" role="status">
                <h2 id="fb-title">Thank you</h2>
                <p id="fb-lede" class="lede">We got your feedback and will read it.</p>
                <div class="actions" style="justify-content:center">
                  <button #done type="button" class="ui-btn ui-btn--primary" (click)="hide()">Close</button>
                </div>
              </div>
            } @else {
              <h2 id="fb-title">Send feedback</h2>
              <p id="fb-lede" class="lede">Tell us what is broken, what you would like, or which tool to build next.</p>
              <form (ngSubmit)="submit()" novalidate>
                <fieldset class="types">
                  <legend class="ui-label">What kind of feedback is this?</legend>
                  @for (t of types; track t.value) {
                    <label class="chip" [class.on]="type() === t.value">
                      <input type="radio" name="fb-type" [value]="t.value" [checked]="type() === t.value" (change)="type.set(t.value)" />
                      {{ t.label }}
                    </label>
                  }
                </fieldset>

                <div class="field">
                  <label class="ui-label" for="fb-message">Your message</label>
                  <textarea #msg id="fb-message" name="message" class="ui-field" [maxlength]="maxLength" [ngModel]="message()" (ngModelChange)="message.set($event)"
                    [attr.aria-invalid]="messageProblem() ? 'true' : null" [attr.aria-describedby]="'fb-count'" required
                    placeholder="For bugs, include the steps, the video format and size, and your browser."></textarea>
                  <div class="row">
                    <span class="ui-hint">@if (messageProblem()) { <span class="problem" style="margin:0" role="alert">{{ messageProblem() }}</span> }</span>
                    <span id="fb-count" class="ui-hint count" [class.over]="message().length >= maxLength">{{ message().length }} / {{ maxLength }}</span>
                  </div>
                </div>

                <div class="field">
                  <label class="ui-label" for="fb-email">Email (optional, so we can reply)</label>
                  <input id="fb-email" name="email" type="email" class="ui-field" autocomplete="email" inputmode="email" maxlength="254" placeholder="your@email.com"
                    [ngModel]="email()" (ngModelChange)="onEmail($event)" [attr.aria-invalid]="emailProblem() ? 'true' : null" />
                  @if (emailProblem()) { <p class="problem" role="alert">{{ emailProblem() }}</p> }
                </div>

                <div class="trap" aria-hidden="true">
                  <label>Website <input type="text" name="website" tabindex="-1" autocomplete="off" [ngModel]="website()" (ngModelChange)="website.set($event)" /></label>
                </div>

                @if (state() === 'failed') {
                  <p class="problem" role="alert">{{ failure() }}</p>
                }

                <div class="actions">
                  <button type="button" class="ui-btn ui-btn--secondary" (click)="hide()" [disabled]="state() === 'sending'">Cancel</button>
                  <button type="submit" class="ui-btn ui-btn--primary" [attr.aria-busy]="state() === 'sending' ? 'true' : null" [disabled]="state() === 'sending'">
                    {{ state() === 'sending' ? 'Sending...' : state() === 'failed' ? 'Try again' : 'Send feedback' }}
                  </button>
                </div>
              </form>
            }
          </div>
        </div>
      }
    }
  `,
})
export class FeedbackWidgetComponent {
  private readonly service = inject(FeedbackService);
  private readonly api = inject(ApiService);
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);

  private readonly fab = viewChild<ElementRef<HTMLButtonElement>>('fab');
  private readonly sheet = viewChild<ElementRef<HTMLElement>>('sheet');
  private readonly msg = viewChild<ElementRef<HTMLTextAreaElement>>('msg');
  private readonly doneBtn = viewChild<ElementRef<HTMLButtonElement>>('done');

  protected readonly types = TYPES;
  protected readonly maxLength = FEEDBACK_MAX_LENGTH;

  protected readonly ready = signal(false);
  protected readonly open = signal(false);
  protected readonly state = signal<SendState>('idle');
  protected readonly failure = signal('');
  protected readonly type = signal<FeedbackType>('bug');
  protected readonly message = signal('');
  protected readonly email = signal('');
  protected readonly website = signal('');
  private readonly tried = signal(false);
  private emailEdited = false;
  private prefilled = false;

  protected readonly messageProblem = computed(() => (this.tried() && this.message().trim() === '' ? 'Please write your message.' : ''));
  protected readonly emailProblem = computed(() => {
    const e = this.email().trim();
    return this.tried() && e !== '' && !EMAIL_SHAPE.test(e) ? 'That email address does not look right.' : '';
  });

  constructor() {
    // Browser only, after the first render, so the prerendered pages do not change.
    afterNextRender(() => {
      if (!isPrerendering(window)) this.ready.set(true);
    });
  }

  protected show(): void {
    this.state.set('idle');
    this.failure.set('');
    this.open.set(true);
    this.prefillEmail();
    // The dialog is added on the next change detection; focus the message box then.
    setTimeout(() => this.msg()?.nativeElement.focus());
  }

  protected hide(): void {
    if (this.state() === 'sending') return;
    const wasSent = this.state() === 'sent';
    this.open.set(false);
    if (wasSent) this.resetForm();
    this.state.set('idle');
    setTimeout(() => this.fab()?.nativeElement.focus());
  }

  protected onEmail(value: string): void {
    this.emailEdited = true;
    this.email.set(value);
  }

  protected onKeydown(event: KeyboardEvent): void {
    if (event.key === 'Escape') {
      event.stopPropagation();
      this.hide();
      return;
    }
    if (event.key !== 'Tab') return;
    const root = this.sheet()?.nativeElement;
    if (!root) return;
    const items = Array.from(root.querySelectorAll<HTMLElement>('button, input:not([tabindex="-1"]), textarea')).filter((el) => !(el as HTMLButtonElement).disabled && el.offsetParent !== null);
    if (items.length === 0) return;
    const first = items[0];
    const last = items[items.length - 1];
    const active = document.activeElement;
    if (event.shiftKey && active === first) {
      event.preventDefault();
      last.focus();
    } else if (!event.shiftKey && active === last) {
      event.preventDefault();
      first.focus();
    }
  }

  protected submit(): void {
    if (this.state() === 'sending') return;
    this.tried.set(true);
    if (this.messageProblem() || this.emailProblem()) return;
    this.state.set('sending');
    this.service
      .send({
        type: this.type(),
        message: this.message().trim(),
        email: this.email().trim(),
        page: this.currentPath(),
        website: this.website(),
        client: clientDetails(),
      })
      .subscribe({
        next: () => {
          this.state.set('sent');
          setTimeout(() => this.doneBtn()?.nativeElement.focus());
        },
        error: (err: unknown) => {
          this.failure.set(this.messageFor(err));
          this.state.set('failed');
        },
      });
  }

  private messageFor(err: unknown): string {
    if (err instanceof HttpErrorResponse) {
      const m = (err.error as { message?: unknown } | null)?.message;
      // 4xx messages come from the API and are written for the sender; others are generic.
      if (err.status >= 400 && err.status < 500 && err.status !== 401 && typeof m === 'string' && m) return m;
    }
    return 'We could not send your feedback. Check your connection and try again.';
  }

  private currentPath(): string {
    const url = this.router.url || '/';
    const cut = url.search(/[?#]/);
    return cut >= 0 ? url.slice(0, cut) : url;
  }

  /** Fills the reply address for a signed-in person, once, and never over what they typed. */
  private prefillEmail(): void {
    if (this.prefilled || this.emailEdited || !this.auth.isAuthenticated()) return;
    this.prefilled = true;
    this.api.get<UserProfile>('/auth/me', undefined, true, new HttpContext().set(SUPPRESS_GLOBAL_ERROR, true)).subscribe({
      next: (me) => {
        if (!this.emailEdited && this.email() === '' && me?.email) this.email.set(me.email);
      },
      error: () => {
        this.prefilled = false;
      },
    });
  }

  private resetForm(): void {
    this.message.set('');
    this.type.set('bug');
    this.tried.set(false);
    this.website.set('');
    // The reply address stays for the next message.
  }
}
