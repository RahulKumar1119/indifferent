import { TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { BehaviorSubject } from 'rxjs';
import { WhatsNewComponent } from './whats-new.component';
import { ReleaseNote } from './whats-new.service';
import { environment } from '../../../environments/environment';

const URL = `${environment.apiUrl}/whats-new`;

const NOTES: ReleaseNote[] = [
  {
    version: 'v1.11.0',
    title: "What's New Page",
    summary: 'Every release, in the app.',
    publishedAt: '2026-12-01T09:00:00Z',
    highlights: [
      { title: 'Release notes', text: 'One page per release.' },
      { title: '', text: 'A highlight without a title.' },
    ],
  },
  { version: 'v1.10.0', title: 'Caption Studio', summary: '', publishedAt: '2026-11-20T14:07:04Z', highlights: [] },
];

describe('WhatsNewComponent', () => {
  function setup(version: string | null, answer: ReleaseNote[] | 'error' = NOTES) {
    const params = new BehaviorSubject(convertToParamMap(version ? { version } : {}));
    TestBed.configureTestingModule({
      imports: [WhatsNewComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        { provide: ActivatedRoute, useValue: { paramMap: params.asObservable(), snapshot: {} } },
      ],
    });
    const fixture = TestBed.createComponent(WhatsNewComponent);
    const http = TestBed.inject(HttpTestingController);
    fixture.detectChanges();
    const req = http.expectOne(URL);
    if (answer === 'error') req.flush('no', { status: 500, statusText: 'Server Error' });
    else req.flush({ announcements: answer });
    fixture.detectChanges();
    const el = fixture.nativeElement as HTMLElement;
    return { fixture, http, el, req, params };
  }

  afterEach(() => TestBed.inject(HttpTestingController).verify());

  it('lists every approved release, newest first, with version, date, title and summary', () => {
    const { el, req } = setup(null);
    expect(req.request.withCredentials).toBeFalse(); // public: no sign-in
    const items = el.querySelectorAll('[data-testid="list"] > li');
    expect(items.length).toBe(2);
    expect(items[0].textContent).toContain('v1.11.0');
    expect(items[0].textContent).toContain('1 December 2026');
    expect(items[0].textContent).toContain("What's New Page");
    expect(items[0].textContent).toContain('Every release, in the app.');
    expect(items[1].textContent).toContain('Caption Studio');
    const link = items[0].querySelector('a.more') as HTMLAnchorElement;
    expect(link.getAttribute('href')).toBe('/whats-new/v1.11.0');
    expect(el.textContent).not.toMatch(/github/i);
  });

  it('shows one release with its highlights', () => {
    const { el } = setup('v1.11.0');
    expect(el.querySelector('[data-testid="title"]')!.textContent).toContain("What's New Page");
    const hl = el.querySelectorAll('[data-testid="highlights"] li');
    expect(hl.length).toBe(2);
    expect(hl[0].querySelector('h3')!.textContent).toContain('Release notes');
    expect(hl[1].querySelector('h3')).toBeNull();
    expect(el.textContent).toContain('All updates');
    expect(document.title).toContain('v1.11.0');
  });

  it('says so for a version that is not announced', () => {
    const { el } = setup('v9.9.9');
    expect(el.querySelector('[data-testid="not-found"]')!.textContent).toContain('v9.9.9');
  });

  it('says there is nothing yet when the list is empty', () => {
    const { el } = setup(null, []);
    expect(el.querySelector('[data-testid="empty"]')).toBeTruthy();
  });

  it('offers a retry when the list cannot be loaded', () => {
    const { el, fixture, http } = setup(null, 'error');
    expect(el.textContent).toContain("couldn't load");
    (el.querySelector('[data-testid="retry"]') as HTMLButtonElement).click();
    http.expectOne(URL).flush({ announcements: NOTES });
    fixture.detectChanges();
    expect(el.querySelectorAll('[data-testid="list"] > li').length).toBe(2);
  });

  it('puts the list in search results, with its own canonical address and a description', () => {
    setup(null);
    expect(document.querySelector('meta[name="robots"]')?.getAttribute('content')).toBe('index, follow');
    expect(document.querySelector('link[rel="canonical"]')?.getAttribute('href')).toBe('https://indifferent.fun/whats-new/');
    expect(document.querySelector('meta[name="description"]')?.getAttribute('content')).toContain('release by release');
    expect(document.title).toBe("What's new | Indifferent");
  });
  it('keeps a single release out of search results: it is not prerendered', () => {
    setup('v1.11.0');
    expect(document.querySelector('meta[name="robots"]')?.getAttribute('content')).toContain('noindex');
    // A version looks like a file name ("v1.11.0"), so the site's address rule
    // (shared/site-url.ts) leaves it without a trailing slash, as its links do.
    expect(document.querySelector('link[rel="canonical"]')?.getAttribute('href')).toBe('https://indifferent.fun/whats-new/v1.11.0');
  });
});
