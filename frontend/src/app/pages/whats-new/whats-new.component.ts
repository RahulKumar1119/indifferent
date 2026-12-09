import { Component, DOCUMENT, OnInit, computed, inject, signal } from '@angular/core';
import { DatePipe } from '@angular/common';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { PublicHeaderComponent } from '../../shared/components/public-header/public-header.component';
import { SiteFooterComponent } from '../../shared/components/site-footer/site-footer.component';
import { ROBOTS_INDEX, ROBOTS_NOINDEX, setCanonical, setPageSeo, setRobots } from '../../shared/seo';
import { siteUrl } from '../../shared/site-url';
import { ReleaseNote, WhatsNewService } from './whats-new.service';

type State = 'loading' | 'ready' | 'error';

/**
 * What's New (#370): every release an admin approved, newest first, for
 * anyone, signed in or not and whether or not they get product emails.
 *
 *   /whats-new            the list: version, date, title and summary
 *   /whats-new/:version   one release's full notes, with its highlights
 *
 * The notes come from the API, which keeps only reviewed text: nothing links
 * to the (private) GitHub repository.
 */
@Component({
  selector: 'app-whats-new',
  standalone: true,
  imports: [PublicHeaderComponent, SiteFooterComponent, RouterLink, DatePipe],
  styles: [`
    :host { display: block; }
    .page { background: var(--color-paper); color: var(--color-ink); font-family: var(--font-body); font-size: var(--type-md); line-height: 1.55; min-height: 100dvh; }
    /* The public header is fixed; the content starts below it, as on Help. */
    .wrap { max-width: var(--container); margin-inline: auto; padding: calc(56px + var(--space-3xl)) var(--gutter) var(--space-2xl); }
    .col { max-width: 44rem; }
    h1 { margin: 0; font-family: var(--font-display); font-weight: 500; font-size: var(--type-display-s); line-height: 1.05; letter-spacing: var(--tracking-display); text-wrap: balance; }
    .lead { margin: var(--space-md) 0 0; font-size: var(--type-lead); color: var(--color-ink-2); }
    .list { list-style: none; margin: var(--space-xl) 0 0; padding: 0; display: grid; gap: var(--space-lg); }
    article { padding-top: var(--space-lg); border-top: 1px solid var(--color-rule); }
    .meta { margin: 0; font-size: var(--type-sm); color: var(--color-muted); display: flex; flex-wrap: wrap; gap: var(--space-xs); align-items: center; }
    .version { display: inline-flex; padding: 0 var(--space-xs); border: 1px solid var(--color-rule); border-radius: var(--radius-pill); color: var(--color-ink-2); }
    h2 { margin: var(--space-xs) 0 0; font-size: var(--type-xl); line-height: 1.25; }
    h2 a { color: var(--color-ink); text-decoration: none; }
    h2 a:hover { text-decoration: underline; text-underline-offset: 0.2em; }
    .summary { margin: var(--space-xs) 0 0; color: var(--color-ink-2); }
    .more { display: inline-flex; align-items: center; min-height: 44px; color: var(--color-accent-text); font-weight: 600; text-decoration: underline; text-underline-offset: 0.2em; }
    .back { display: inline-flex; align-items: center; min-height: 44px; font-size: var(--type-sm); color: var(--color-muted); }
    .hl { list-style: none; margin: var(--space-lg) 0 0; padding: 0; display: grid; gap: var(--space-md); }
    .hl li { padding: var(--space-md); border-radius: var(--radius-control); background: var(--color-paper-2); }
    .hl h3 { margin: 0; font-size: var(--type-md); }
    .hl p { margin: var(--space-2xs) 0 0; color: var(--color-ink-2); }
    .state { margin: var(--space-xl) 0 0; color: var(--color-ink-2); }
    a:focus-visible { outline: 2px solid var(--color-focus); outline-offset: 2px; border-radius: 2px; }
  `],
  template: `
    <div class="page hm hm-on-light">
      <app-public-header />
      <main id="main">
        <div class="wrap"><div class="col">
          @if (version()) {
            <a routerLink="/whats-new" class="back">All updates</a>
          }
          @switch (state()) {
            @case ('loading') {
              <h1>{{ version() ? 'Release notes' : "What's new" }}</h1>
              <p class="state" role="status">Loading</p>
            }
            @case ('error') {
              <h1>{{ version() ? 'Release notes' : "What's new" }}</h1>
              <p class="state" role="alert">We couldn't load the updates. Please try again in a minute.</p>
              <button type="button" class="ui-btn ui-btn--secondary" (click)="fetch()" data-testid="retry">Try again</button>
            }
            @case ('ready') {
              @if (version()) {
                @if (selected(); as r) {
                  <p class="meta"><span class="version">{{ r.version }}</span><time [attr.datetime]="r.publishedAt">{{ r.publishedAt | date: 'd MMMM y' }}</time></p>
                  <h1 data-testid="title">{{ r.title }}</h1>
                  @if (r.summary) {
                    <p class="lead">{{ r.summary }}</p>
                  }
                  @if (r.highlights.length) {
                    <ul class="hl" data-testid="highlights">
                      @for (h of r.highlights; track $index) {
                        <li>
                          @if (h.title) {
                            <h3>{{ h.title }}</h3>
                          }
                          <p>{{ h.text }}</p>
                        </li>
                      }
                    </ul>
                  }
                } @else {
                  <h1>Release notes</h1>
                  <p class="state" data-testid="not-found">There are no notes for {{ version() }}. It may not be announced yet.</p>
                }
              } @else {
                <h1>What's new</h1>
                <p class="lead">What changed in Indifferent, release by release.</p>
                @if (notes().length === 0) {
                  <p class="state" data-testid="empty">Nothing here yet. New releases appear on this page.</p>
                } @else {
                  <ol class="list" reversed data-testid="list">
                    @for (r of notes(); track r.version) {
                      <li>
                        <article [attr.aria-labelledby]="'r-' + $index">
                          <p class="meta"><span class="version">{{ r.version }}</span><time [attr.datetime]="r.publishedAt">{{ r.publishedAt | date: 'd MMMM y' }}</time></p>
                          <h2 [id]="'r-' + $index"><a [routerLink]="['/whats-new', r.version]">{{ r.title }}</a></h2>
                          @if (r.summary) {
                            <p class="summary">{{ r.summary }}</p>
                          }
                          <a [routerLink]="['/whats-new', r.version]" class="more" [attr.aria-label]="'Release notes for ' + r.version">Release notes</a>
                        </article>
                      </li>
                    }
                  </ol>
                }
              }
            }
          }
        </div></div>
      </main>
      <app-site-footer />
    </div>
  `,
})
export class WhatsNewComponent implements OnInit {
  private readonly service = inject(WhatsNewService);
  private readonly route = inject(ActivatedRoute);
  private readonly document = inject(DOCUMENT);

  readonly state = signal<State>('loading');
  readonly notes = signal<ReleaseNote[]>([]);
  readonly version = signal<string | null>(null);
  readonly selected = computed(() => this.notes().find((n) => n.version === this.version()) ?? null);

  ngOnInit(): void {
    this.route.paramMap.subscribe((p) => {
      this.version.set(p.get('version'));
      this.setSeo();
    });
    this.fetch();
  }

  fetch(): void {
    this.state.set('loading');
    this.service.list().subscribe({
      next: (list) => {
        this.notes.set(list);
        this.state.set('ready');
        this.setSeo();
      },
      error: () => this.state.set('error'),
    });
  }

  /**
   * The list is a public page in search results and the sitemap; it is
   * prerendered with the releases in it. A single release's page is built from
   * live data that is not known when the site is built, so it is not prerendered
   * and stays out of search results.
   */
  private setSeo(): void {
    const v = this.version();
    if (!v) {
      setPageSeo(this.document, {
        title: "What's new | Indifferent",
        description: 'What changed in Indifferent, release by release: new tools, features and fixes, with the date of each release.',
        canonical: siteUrl('/whats-new'),
      });
      setRobots(this.document, ROBOTS_INDEX);
      return;
    }
    const r = this.selected();
    this.document.title = r ? `${r.title} (${r.version}) | What's new | Indifferent` : "What's new | Indifferent";
    setCanonical(this.document, siteUrl(`/whats-new/${v}`));
    setRobots(this.document, ROBOTS_NOINDEX);
  }
}
