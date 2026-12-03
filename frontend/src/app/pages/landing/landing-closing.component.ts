import { Component, inject } from '@angular/core';
import { RouterLink } from '@angular/router';
import { CookieConsentService } from '../../core/consent/consent.service';

/** The end of the home page: the journal, who runs the site, and the footer. */
@Component({
  selector: 'app-landing-closing',
  standalone: true,
  imports: [RouterLink],
  styles: [`
    :host { display: block; }
    .wrap { width: min(var(--container), 100%); margin-inline: auto; padding-inline: var(--gutter); }
    .serif { font-family: var(--font-display); font-weight: 500; letter-spacing: var(--tracking-display); line-height: 1.04; overflow-wrap: break-word; min-width: 0; text-wrap: balance; margin: 0; }
    h2.serif { font-size: var(--type-section); max-width: 22ch; }
    p { margin: 0; }
    .muted { color: var(--color-muted); }
    .body { color: var(--color-ink-2); max-width: 56ch; margin-top: var(--space-md); }
    .closing { background: var(--color-paper); color: var(--color-ink); padding: var(--space-3xl) 0 var(--space-xl); }
    .closing a { color: inherit; }
    .foot-mail { display: inline-flex; align-items: center; min-height: 44px; text-underline-offset: 0.2em; }
    .closing .ui-btn--primary { color: var(--color-accent-ink); white-space: nowrap; }
    .actions { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-md); margin-top: var(--space-xl); }
    .pair { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-2xl); }
    @media (min-width: 64rem) { .pair { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
    .wordmark { margin: var(--space-3xl) 0 0; text-align: center; font-family: var(--font-display); font-weight: 500; line-height: 1; letter-spacing: -0.03em; font-size: clamp(2.5rem, 12vw, 9rem); color: var(--color-ink-2); user-select: none; overflow-wrap: anywhere; }
    .foot-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--space-xl); margin-top: var(--space-2xl); padding-top: var(--space-xl); border-top: 1px solid var(--color-rule); }
    @media (min-width: 48rem) { .foot-grid { grid-template-columns: repeat(4, minmax(0, 1fr)); } }
    .foot-title { margin: 0 0 var(--space-xs); font-size: var(--type-sm); color: var(--color-muted); }
    .foot-grid ul { list-style: none; margin: 0; padding: 0; }
    .foot-link { display: inline-flex; align-items: center; min-height: 44px; min-width: 44px; font-size: var(--type-sm); color: var(--color-ink-2); text-underline-offset: 0.2em; }
    button.foot-link { background: none; border: 0; padding: 0; font-family: inherit; cursor: pointer; text-align: start; }
    .foot-link:hover { color: var(--color-ink); text-decoration: underline; }
    .legal { display: flex; flex-wrap: wrap; justify-content: space-between; gap: var(--space-sm); margin-top: var(--space-xl); padding-top: var(--space-lg); border-top: 1px solid var(--color-rule); font-size: var(--type-xs); color: var(--color-muted); }
    .closing a:focus-visible, .foot-link:focus-visible { outline: 2px solid var(--color-focus); outline-offset: 2px; border-radius: 2px; }

  `],
  template: `
  <section class="closing">
    <div class="wrap">
      <div class="pair">
        <div>
          <h2 class="serif">Read the journal.</h2>
          <p class="body">
            Guides to the tools: how AI clipping works, how to format a quiz file, how to watermark in your browser, and which video format to export.
            There is no email list. New articles show up in the journal and in an RSS feed.
          </p>
          <p class="actions">
            <a routerLink="/blog" class="ui-btn ui-btn--primary">Open the journal</a>
            <a href="/feed.xml" class="ui-btn ui-btn--secondary">RSS feed</a>
          </p>
        </div>
        <div>
          <h2 class="serif">Who runs this.</h2>
          <p class="body">
            Indifferent is built and maintained by one developer. It is in beta, free to use, and there is no sales team behind it.
            If something breaks, you can reach the person who wrote it.
          </p>
          <p class="body">
            <a href="mailto:support@indifferent.fun" class="foot-mail">support&#64;indifferent.fun</a>
          </p>
        </div>
      </div>
      <footer>
        <p class="wordmark" aria-hidden="true">Indifferent</p>
        <div class="foot-grid">
          <div>
            <p class="foot-title">Product</p>
            <ul>
              <li><a href="#process" class="foot-link">How it works</a></li>
              <li><a routerLink="/blog" class="foot-link">Journal</a></li>
              <li><a routerLink="/features/watermark" class="foot-link">Watermark tool</a></li>
              <li><a routerLink="/features/infographic-maker" class="foot-link">Infographic maker</a></li>
              <li><a routerLink="/features/merge-video" class="foot-link">Merge videos</a></li>
              <li><a routerLink="/features/video-to-gif" class="foot-link">Video to GIF</a></li>
              <li><a routerLink="/features/ai-shorts" class="foot-link">AI Shorts generator</a></li>
              <li><a routerLink="/features/story-video" class="foot-link">Story to video</a></li>
              <li><a routerLink="/features/txt-to-video-quiz" class="foot-link">TXT to quiz video</a></li>
            </ul>
          </div>
          <div>
            <p class="foot-title">Studio</p>
            <ul>
              <li><a routerLink="/about" class="foot-link">About</a></li>
              <li><a routerLink="/contact" class="foot-link">Contact</a></li>
              <li><a routerLink="/blog/quiz-file-format-guide" class="foot-link">Format guide</a></li>
            </ul>
          </div>
          <div>
            <p class="foot-title">Legal</p>
            <ul>
              <li><a routerLink="/privacy" class="foot-link">Privacy</a></li>
              <li><a routerLink="/terms" class="foot-link">Terms</a></li>
              <li><button type="button" class="foot-link" (click)="openCookiePreferences($event)">Cookie preferences</button></li>
            </ul>
          </div>
          <div>
            <p class="foot-title">Start</p>
            <a routerLink="/login" class="ui-btn ui-btn--primary">Start creating</a>
            <p class="muted" style="margin-top:var(--space-md);font-size:var(--type-sm)">Stories, quizzes and clips in, video out.</p>
          </div>
        </div>
        <div class="legal">
          <span>© {{ currentYear }} Indifferent. All rights reserved.</span>
          <a href="mailto:support@indifferent.fun" class="foot-mail">support&#64;indifferent.fun</a>
        </div>
      </footer>
    </div>
  </section>
  `,
})
export class LandingClosingComponent {
  private readonly consent = inject(CookieConsentService);
  readonly currentYear = new Date().getFullYear();

  /** Reopens the cookie choices; focus comes back to this button when the panel closes. */
  openCookiePreferences(event: Event): void {
    this.consent.openPreferences(event.currentTarget as HTMLElement);
  }
}
