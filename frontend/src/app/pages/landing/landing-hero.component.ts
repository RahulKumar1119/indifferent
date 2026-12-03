import { Component } from '@angular/core';
import { RouterLink } from '@angular/router';
import { LucideDynamicIcon } from '@lucide/angular';

/**
 * The top of the home page: the headline on the dark panel, a "what are you starting
 * from" picker that works like a prompt box but is plain links, and the main action.
 */
@Component({
  selector: 'app-landing-hero',
  standalone: true,
  imports: [RouterLink, LucideDynamicIcon],
  styles: [`
    :host { display: block; }
    .serif { font-family: var(--font-display); font-weight: 500; letter-spacing: var(--tracking-display); line-height: 1.04; overflow-wrap: break-word; min-width: 0; text-wrap: balance; margin: 0; }
    p { margin: 0; }
    /* Hero: one accent panel, inset from the window edges, everything centred */
    .hero { padding: calc(72px + var(--space-sm)) var(--space-sm) 0; }
    .hero-panel { background: var(--color-paper); color: var(--color-ink); border-radius: var(--radius-surface); padding: var(--space-3xl) var(--gutter) calc(var(--space-4xl) + var(--space-2xl)); }
    .hero-inner { max-width: 60rem; margin-inline: auto; text-align: center; }
    .hero h1 { font-size: var(--type-display); max-width: 18ch; margin-inline: auto; }
    .hero h1 em { font-style: italic; color: var(--color-accent-text); }
    .hero .lead { font-size: var(--type-lead); line-height: 1.45; max-width: 44ch; margin: var(--space-lg) auto 0; color: var(--color-ink-2); }

    /* The picker: three ways in, like a prompt box, but plain links */
    .starter { margin: var(--space-xl) auto 0; max-width: 46rem; background: var(--color-paper); color: var(--color-ink); border-radius: var(--radius-surface); padding: var(--space-md); text-align: start; box-shadow: 0 24px 48px -24px color-mix(in oklab, var(--color-ink) 45%, transparent); }
    .starter-q { font-size: var(--type-sm); color: var(--color-muted); padding: var(--space-2xs) var(--space-xs) var(--space-sm); }
    .starter ul { list-style: none; margin: 0; padding: 0; display: grid; gap: var(--space-xs); }
    @media (min-width: 48rem) { .starter ul { grid-template-columns: repeat(3, minmax(0, 1fr)); } }
    .start { display: flex; flex-direction: column; gap: var(--space-2xs); height: 100%; padding: var(--space-md); border: 1px solid var(--color-rule); border-radius: var(--radius-control); color: inherit; text-decoration: none; background: var(--color-paper-2); transition: border-color var(--dur-short) var(--ease-out), background-color var(--dur-short) var(--ease-out); }
    .start:hover { border-color: var(--color-accent); background: var(--color-paper); }
    .start:focus-visible { outline: 2px solid var(--color-focus); outline-offset: 2px; }
    .start svg { color: var(--color-accent-text); }
    .start-title { font-weight: 600; margin-top: var(--space-2xs); }
    .start-text { font-size: var(--type-sm); color: var(--color-muted); }
    .starter-free { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2xs) var(--space-md); padding: var(--space-sm) var(--space-xs) var(--space-2xs); font-size: var(--type-sm); color: var(--color-muted); }
    .starter-free a { display: inline-flex; align-items: center; min-height: 44px; color: var(--color-accent-text); font-weight: 600; text-underline-offset: 0.2em; }
    .hero-actions { display: flex; flex-wrap: wrap; justify-content: center; gap: var(--space-md); margin-top: var(--space-xl); }

    .starter-free a:focus-visible { outline: 2px solid var(--color-focus); outline-offset: 2px; border-radius: 2px; }
    @media (max-width: 40rem) { .hero-panel { padding-top: var(--space-2xl); } }
    @media (prefers-reduced-motion: reduce) { .start { transition: none; } }
  `],
  template: `
    <!-- Hero: the headline, one sentence, three ways in, one action -->
    <section class="hero" aria-labelledby="hero-title">
      <div class="hero-panel hm-on-dark">
        <div class="hero-inner">
          <h1 id="hero-title" class="serif">Turn your stories into <em>captivating videos.</em></h1>
          <p class="lead">Transform written stories into narrated videos with automatically generated scenes.</p>

          <nav class="starter hm-on-light" aria-label="Start a video">
            <p class="starter-q">What are you starting from?</p>
            <ul>
              @for (s of starts; track s.href) {
                <li>
                  <a [routerLink]="s.href" class="start">
                    <svg [lucideIcon]="s.icon" [size]="22" aria-hidden="true"></svg>
                    <span class="start-title">{{ s.title }}</span>
                    <span class="start-text">{{ s.text }}</span>
                  </a>
                </li>
              }
            </ul>
            <p class="starter-free">
              <span>Free in your browser, no account:</span>
              <a routerLink="/tools/add-watermark">Watermark</a>
              <a routerLink="/tools/infographic-maker">Infographic maker</a>
              <a routerLink="/tools/merge-video">Merge videos</a>
              <a routerLink="/tools/video-to-gif">Video to GIF</a>
            </p>
          </nav>

          <div class="hero-actions">
            <a routerLink="/story" class="ui-btn ui-btn--primary">Create my first video</a>
            <a href="#demo" class="ui-btn ui-btn--secondary">Watch the demo</a>
          </div>
        </div>
      </div>
    </section>
  `,
})
export class LandingHeroComponent {
  /** The three ways in, shown in the hero like a prompt box. Each goes straight to its editor (sign-in first if needed). */
  starts = [
    { icon: 'clapperboard', title: 'A written story', text: 'A narrated vertical video, up to 90 seconds', href: '/story' },
    { icon: 'file-text', title: 'A quiz in a text file', text: 'A narrated 1080p quiz video', href: '/projects/new' },
    { icon: 'scissors', title: 'A long video or podcast', text: 'Up to 3 captioned vertical clips', href: '/shorts' },
  ];
}
