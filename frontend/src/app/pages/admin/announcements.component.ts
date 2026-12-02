import { Component, DOCUMENT, OnInit, inject, signal } from '@angular/core';
import { DatePipe } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { HttpErrorResponse } from '@angular/common/http';
import { NavbarComponent } from '../../shared/components/navbar/navbar.component';
import { ROBOTS_NOINDEX, setRobots } from '../../shared/seo';
import {
  Announcement,
  AnnouncementContent,
  AnnouncementPreview,
  AnnouncementsService,
  Highlight,
} from './announcements.service';

type Load = 'loading' | 'ready' | 'forbidden' | 'error';

const STATUS_LABEL: Record<string, string> = {
  draft: 'Draft',
  approved: 'Approved, not sent',
  sending: 'Sending',
  sent: 'Sent',
  skipped: 'Not announced',
};

/**
 * /admin/announcements (#370): GitHub releases arrive here as drafts. An admin
 * edits the words, previews the email, approves the revision they read, and
 * only then sends it to everyone who opted in. The server decides who is an
 * admin; this page just shows its answer.
 */
@Component({
  selector: 'app-admin-announcements',
  standalone: true,
  imports: [NavbarComponent, FormsModule, DatePipe],
  styles: [`
    :host { display: block; }
    .layout { display: grid; gap: var(--space-lg); }
    @media (min-width: 64rem) { .layout { grid-template-columns: minmax(16rem, 1fr) minmax(0, 2.4fr); align-items: start; } }
    h1 { margin: 0 0 var(--space-md); font-family: var(--font-display); font-weight: 500; font-size: var(--type-2xl); }
    .list { list-style: none; margin: 0; padding: 0; display: grid; gap: var(--space-xs); }
    .item { width: 100%; text-align: left; padding: var(--space-sm) var(--space-md); border: 1px solid var(--color-rule); border-radius: var(--radius-control); background: transparent; color: var(--color-ink); cursor: pointer; font: inherit; }
    .item[aria-current='true'] { border-color: var(--color-accent); background: var(--color-paper-2); }
    .item strong { display: block; }
    .meta { font-size: var(--type-sm); color: var(--color-muted); }
    .field { display: grid; gap: var(--space-2xs); margin-top: var(--space-md); }
    textarea.ui-field { min-height: 5rem; resize: vertical; font: inherit; }
    .hl { border: 1px solid var(--color-rule); border-radius: var(--radius-control); padding: var(--space-sm); margin-top: var(--space-sm); display: grid; gap: var(--space-xs); }
    .row { display: flex; flex-wrap: wrap; gap: var(--space-sm); margin-top: var(--space-md); align-items: center; }
    .counts { display: flex; flex-wrap: wrap; gap: var(--space-md); margin: var(--space-sm) 0 0; padding: 0; list-style: none; font-size: var(--type-sm); }
    .note { margin: var(--space-sm) 0 0; font-size: var(--type-sm); color: var(--color-ink-2); }
    .error { margin: var(--space-sm) 0 0; font-size: var(--type-sm); font-weight: 500; color: var(--color-negative); }
    pre { white-space: pre-wrap; overflow-wrap: anywhere; font-size: var(--type-sm); background: var(--color-paper-2); padding: var(--space-md); border-radius: var(--radius-control); max-height: 28rem; overflow: auto; }
  `],
  template: `
    <div class="ui-app">
      <app-navbar />
      <main id="main" class="ui-app-main hm">
        <h1>Release announcements</h1>
        @switch (load()) {
          @case ('loading') { <p role="status">Loading</p> }
          @case ('forbidden') { <p role="alert" data-testid="forbidden">This page is for admins only.</p> }
          @case ('error') {
            <p role="alert">We couldn't load the announcements.</p>
            <button type="button" class="ui-btn ui-btn--secondary" (click)="fetch()">Try again</button>
          }
          @case ('ready') {
            @if (list().length === 0) {
              <p data-testid="empty">No releases yet. A draft appears here when a release is published on GitHub.</p>
            } @else {
              <div class="layout">
                <ul class="list" aria-label="Releases">
                  @for (a of list(); track a.id) {
                    <li>
                      <button type="button" class="item" [attr.aria-current]="a.id === selected()?.id" (click)="select(a)">
                        <strong>{{ a.version }}: {{ a.content.title }}</strong>
                        <span class="meta">{{ label(a) }} · {{ a.publishedAt | date: 'd MMM y' }}</span>
                      </button>
                    </li>
                  }
                </ul>

                @if (selected(); as a) {
                  <section class="ui-card" aria-labelledby="ed-title" data-testid="editor">
                    <h2 id="ed-title" class="ui-card-title">{{ a.version }} · {{ label(a) }}</h2>
                    <p class="meta">Revision {{ a.revision }}@if (a.approvedBy) {, approved {{ a.approvedAt | date: 'd MMM y, HH:mm' }}}</p>

                    @if (editable(a)) {
                      <div class="field">
                        <label class="ui-label" for="ann-title">Title</label>
                        <input id="ann-title" class="ui-field" [(ngModel)]="draft.title" maxlength="120" data-testid="title">
                      </div>
                      <div class="field">
                        <label class="ui-label" for="ann-summary">Summary</label>
                        <textarea id="ann-summary" class="ui-field" [(ngModel)]="draft.summary" maxlength="600" data-testid="summary"></textarea>
                      </div>
                      <p class="note">Plain text only: links, issue numbers and mentions are removed when you save.</p>
                      @for (h of draft.highlights; track $index; let i = $index) {
                        <div class="hl">
                          <label class="ui-label" [for]="'hl-t-' + i">Highlight {{ i + 1 }} title</label>
                          <input class="ui-field" [id]="'hl-t-' + i" [(ngModel)]="h.title" maxlength="80">
                          <label class="ui-label" [for]="'hl-x-' + i">Highlight {{ i + 1 }} text</label>
                          <textarea class="ui-field" [id]="'hl-x-' + i" [(ngModel)]="h.text" maxlength="400"></textarea>
                          <button type="button" class="ui-btn ui-btn--quiet" (click)="removeHighlight(i)">Remove highlight {{ i + 1 }}</button>
                        </div>
                      }
                      <div class="row">
                        @if (draft.highlights.length < 10) {
                          <button type="button" class="ui-btn ui-btn--secondary" (click)="addHighlight()">Add a highlight</button>
                        }
                        <button type="button" class="ui-btn ui-btn--primary" [disabled]="busy()" (click)="save(a)" data-testid="save">Save</button>
                      </div>
                    } @else {
                      <p data-testid="locked">{{ a.content.title }}</p>
                      <p class="note">{{ a.content.summary }}</p>
                    }

                    <div class="row">
                      <button type="button" class="ui-btn ui-btn--secondary" [disabled]="busy() || dirty()" (click)="showPreview(a)" data-testid="preview">Preview the email</button>
                      @if (a.status === 'draft') {
                        <button type="button" class="ui-btn ui-btn--primary" [disabled]="busy() || dirty()" (click)="approve(a)" data-testid="approve">Approve revision {{ a.revision }}</button>
                      }
                      @if (a.status === 'approved') {
                        <button type="button" class="ui-btn ui-btn--primary" [disabled]="busy() || dirty()" (click)="send(a)" data-testid="send">Send to everyone who opted in</button>
                      }
                      @if (a.status === 'draft' || a.status === 'approved') {
                        <button type="button" class="ui-btn ui-btn--quiet" [disabled]="busy()" (click)="skip(a)" data-testid="skip">Do not announce this release</button>
                      }
                    </div>
                    <p class="note">Once approved, it shows on <a href="/whats-new" target="_blank" rel="noopener">What's new</a> for everyone, emailed or not.</p>
                    @if (dirty()) {
                      <p class="note" data-testid="unsaved">Save your changes before you preview or approve them.</p>
                    }
                    @if (message()) {
                      <p class="error" role="alert" data-testid="error">{{ message() }}</p>
                    }

                    @if (a.status === 'sending' || a.status === 'sent') {
                      <h3 class="ui-card-title" style="margin-top: var(--space-lg)">Delivery</h3>
                      <ul class="counts" data-testid="delivery">
                        <li>Scheduled: {{ a.delivery.scheduled }}</li>
                        <li>Sent: {{ a.delivery.sent }}</li>
                        <li>Not sent (no consent, unconfirmed or suppressed): {{ a.delivery.skipped }}</li>
                        <li>Failed: {{ a.delivery.failed }}</li>
                      </ul>
                      <p class="note">Bounces and complaints are counted by SES, in CloudWatch, under the release campaign.</p>
                    }

                    @if (preview(); as p) {
                      <h3 class="ui-card-title" style="margin-top: var(--space-lg)">Preview</h3>
                      <p class="meta">Subject: {{ p.subject }}</p>
                      <pre data-testid="preview-text">{{ p.text }}</pre>
                    }
                  </section>
                }
              </div>
            }
          }
        }
      </main>
    </div>
  `,
})
export class AnnouncementsComponent implements OnInit {
  private readonly service = inject(AnnouncementsService);
  private readonly document = inject(DOCUMENT);

  readonly load = signal<Load>('loading');
  readonly list = signal<Announcement[]>([]);
  readonly selected = signal<Announcement | null>(null);
  readonly busy = signal(false);
  readonly message = signal('');
  readonly preview = signal<AnnouncementPreview | null>(null);
  /** The editor's copy of the selected announcement's content. */
  draft: { title: string; summary: string; highlights: Highlight[] } = { title: '', summary: '', highlights: [] };
  /** The content as last loaded or saved, to tell unsaved edits apart. */
  private saved = '';

  ngOnInit(): void {
    this.document.title = 'Release announcements | Indifferent';
    setRobots(this.document, ROBOTS_NOINDEX);
    this.fetch();
  }

  /** Loads the list. quiet keeps the page and its message while reloading, after a conflict. */
  fetch(quiet = false): void {
    if (!quiet) this.load.set('loading');
    const message = this.message();
    this.service.list().subscribe({
      next: (list) => {
        this.list.set(list);
        this.load.set('ready');
        const keep = list.find((a) => a.id === this.selected()?.id) ?? list[0];
        if (keep) this.select(keep);
        if (quiet) this.message.set(message);
      },
      error: (err: HttpErrorResponse) => this.load.set(err?.status === 403 ? 'forbidden' : 'error'),
    });
  }

  label(a: Announcement): string {
    return STATUS_LABEL[a.status] ?? a.status;
  }

  editable(a: Announcement): boolean {
    return a.status === 'draft' || a.status === 'approved';
  }

  select(a: Announcement): void {
    this.selected.set(a);
    this.preview.set(null);
    this.message.set('');
    this.draft = {
      title: a.content.title,
      summary: a.content.summary,
      highlights: (a.content.highlights ?? []).map((h) => ({ ...h })),
    };
    this.saved = JSON.stringify(this.draft);
  }

  /** True when the editor holds changes that are not saved. */
  dirty(): boolean {
    return this.selected() !== null && JSON.stringify(this.draft) !== this.saved;
  }

  addHighlight(): void {
    this.draft.highlights.push({ title: '', text: '' });
  }

  removeHighlight(i: number): void {
    this.draft.highlights.splice(i, 1);
  }

  save(a: Announcement): void {
    const content: AnnouncementContent = { ...this.draft };
    this.run(this.service.save(a, content));
  }

  approve(a: Announcement): void {
    this.run(this.service.approve(a));
  }

  send(a: Announcement): void {
    if (!this.confirm(`Email "${a.content.title}" to everyone who opted in? This cannot be undone.`)) return;
    this.run(this.service.send(a));
  }

  skip(a: Announcement): void {
    if (!this.confirm('Never announce this release, by email or on What\'s new? It stays in this list.')) return;
    this.run(this.service.skip(a));
  }

  showPreview(a: Announcement): void {
    this.busy.set(true);
    this.service.preview(a).subscribe({
      next: (p) => {
        this.preview.set(p);
        this.busy.set(false);
      },
      error: (err: HttpErrorResponse) => this.failed(err),
    });
  }

  /** A method of its own so tests can answer it. */
  protected confirm(text: string): boolean {
    return window.confirm(text);
  }

  private run(req: ReturnType<AnnouncementsService['approve']>): void {
    this.busy.set(true);
    this.message.set('');
    req.subscribe({
      next: (updated) => {
        this.list.update((l) => l.map((x) => (x.id === updated.id ? updated : x)));
        this.select(updated);
        this.busy.set(false);
      },
      error: (err: HttpErrorResponse) => this.failed(err),
    });
  }

  private failed(err: HttpErrorResponse): void {
    this.busy.set(false);
    this.message.set(err?.error?.message || 'That did not work. Reload the page and try again.');
    if (err?.status === 409) this.fetch(true);
  }
}
