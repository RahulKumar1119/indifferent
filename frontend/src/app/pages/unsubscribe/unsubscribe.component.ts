import { Component, DOCUMENT, OnInit, inject, signal } from '@angular/core';
import { HttpClient, HttpContext, HttpErrorResponse } from '@angular/common/http';
import { Router, RouterLink } from '@angular/router';
import { ActivatedRoute } from '@angular/router';
import { environment } from '../../../environments/environment';
import { AuthService } from '../../core/services/auth.service';
import { SUPPRESS_GLOBAL_ERROR } from '../../core/interceptors/error.interceptor';
import { ROBOTS_NOINDEX, setRobots } from '../../shared/seo';

type State = 'ask' | 'working' | 'done' | 'failed';

/**
 * The page the unsubscribe link in a promotional email opens
 * (/unsubscribe?t=...) (#370). It needs no sign-in. Nothing happens until the
 * person presses the button: mail scanners and link previews open links by
 * themselves, and that must not unsubscribe anyone. Mail clients that offer
 * their own unsubscribe button POST to the API directly and never come here.
 *
 * The token is taken out of the address bar first thing, as on /verify-email.
 */
@Component({
  selector: 'app-unsubscribe',
  standalone: true,
  imports: [RouterLink],
  styles: [`
    :host { display: block; }
    main { min-height: 100dvh; display: flex; align-items: center; justify-content: center; padding: var(--space-xl) var(--gutter); background: var(--color-paper); color: var(--color-ink); font-family: var(--font-body); }
    .panel { width: min(30rem, 100%); }
    .brand { margin: 0; font-size: var(--type-sm); color: var(--color-muted); }
    h1 { margin: var(--space-sm) 0 0; font-family: var(--font-display); font-weight: 500; font-size: var(--type-3xl); line-height: 1.08; letter-spacing: var(--tracking-display); text-wrap: balance; }
    .text { margin: var(--space-md) 0 0; color: var(--color-ink-2); }
    .action { margin-top: var(--space-xl); }
    .links { margin: var(--space-lg) 0 0; font-size: var(--type-sm); color: var(--color-muted); }
    .links a { color: var(--color-accent-text); text-decoration: underline; text-underline-offset: 0.2em; }
  `],
  template: `
    <main class="hm hm-on-light">
      <div class="panel">
        <p class="brand">Indifferent</p>
        @switch (state()) {
          @case ('ask') {
            <h1>Stop product emails?</h1>
            <p class="text">
              You will no longer get tips, feature updates or offers from Indifferent. Emails about your own videos
              and your account are not affected.
            </p>
            <button type="button" class="ui-btn ui-btn--primary action" data-testid="unsubscribe" (click)="unsubscribe()">
              Unsubscribe
            </button>
          }
          @case ('working') {
            <h1 role="status">Unsubscribing</h1>
            <p class="text">One moment.</p>
          }
          @case ('done') {
            <h1 role="status">You are unsubscribed</h1>
            <p class="text">We will not send you product emails again. If one was already on its way, it may still arrive in the next few minutes.</p>
            <p class="links">
              Changed your mind? Turn them back on in <a [routerLink]="signedIn ? '/profile/settings' : '/login'" [queryParams]="signedIn ? null : settingsAfterLogin">Settings</a>.
            </p>
          }
          @case ('failed') {
            <h1>That did not work</h1>
            <p class="text" role="alert">{{ message() }}</p>
            @if (retryable()) {
              <button type="button" class="ui-btn ui-btn--primary action" (click)="unsubscribe()">Try again</button>
            }
            <p class="links">
              You can also turn product emails off in <a [routerLink]="signedIn ? '/profile/settings' : '/login'" [queryParams]="signedIn ? null : settingsAfterLogin">Settings</a>,
              or write to <a href="mailto:support@indifferent.fun">support&#64;indifferent.fun</a>.
            </p>
          }
        }
      </div>
    </main>
  `,
})
export class UnsubscribeComponent implements OnInit {
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly http = inject(HttpClient);
  private readonly auth = inject(AuthService);
  private readonly document = inject(DOCUMENT);

  readonly state = signal<State>('ask');
  readonly message = signal('');
  readonly retryable = signal(false);
  signedIn = false;
  readonly settingsAfterLogin = { next: '/profile/settings' };
  private token = '';

  ngOnInit(): void {
    this.document.title = 'Unsubscribe | Indifferent';
    setRobots(this.document, ROBOTS_NOINDEX);
    this.signedIn = this.auth.isAuthenticated();
    this.token = this.route.snapshot.queryParamMap.get('t') ?? '';
    // Take the token out of the address first, whatever happens next.
    this.router.navigate([], { queryParams: {}, replaceUrl: true });
    if (!this.token) {
      this.fail('This link is incomplete. Open the whole link from the email.', false);
    }
  }

  unsubscribe(): void {
    if (this.state() === 'working') return;
    this.state.set('working');
    this.http
      .post(`${environment.apiUrl}/unsubscribe`, { token: this.token }, { context: new HttpContext().set(SUPPRESS_GLOBAL_ERROR, true) })
      .subscribe({
        next: () => this.state.set('done'),
        error: (err: HttpErrorResponse) => {
          const invalid = err?.status === 400;
          this.fail(err?.error?.message || 'We could not unsubscribe you just now. Please try again in a minute.', !invalid);
        },
      });
  }

  private fail(message: string, retryable: boolean): void {
    this.message.set(message);
    this.retryable.set(retryable);
    this.state.set('failed');
  }
}
