import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { provideLucideIcons, LucideChartColumn, LucideCheck, LucideClapperboard, LucideFileText, LucideImage, LucideMerge, LucideScissors, LucideStamp } from '@lucide/angular';
import { ToolsComponent } from './tools.component';

describe('ToolsComponent', () => {
  function setup(): HTMLElement {
    TestBed.configureTestingModule({
      imports: [ToolsComponent],
      providers: [provideRouter([]), provideLucideIcons(LucideChartColumn, LucideCheck, LucideClapperboard, LucideFileText, LucideImage, LucideMerge, LucideScissors, LucideStamp)],
    });
    const fixture = TestBed.createComponent(ToolsComponent);
    fixture.detectChanges();
    return fixture.nativeElement as HTMLElement;
  }

  it('shows the eight tools in order, each linking to its existing page', () => {
    const el = setup();
    const cards = Array.from(el.querySelectorAll('[data-testid^="tool-"]'));
    expect(cards.map((c) => c.querySelector('h2')!.textContent!.trim())).toEqual([
      'Watermark tool',
      'Infographic maker',
      'Merge videos',
      'Video to GIF',
      'Quiz videos',
      'AI Shorts',
      'Story video',
      'AI thumbnails',
    ]);
    expect(cards.map((c) => c.querySelector('.actions a')!.getAttribute('href'))).toEqual([
      '/tools/add-watermark',
      '/tools/infographic-maker',
      '/tools/merge-video',
      '/tools/video-to-gif',
      '/projects/new',
      '/shorts',
      '/story',
      '/shorts/history',
    ]);
  });

  it('uses real screenshots where they exist and a labelled illustration for thumbnails', () => {
    const el = setup();
    const imgs = Array.from(el.querySelectorAll('[data-testid^="tool-"] img'));
    expect(imgs.length).toBe(7);
    for (const img of imgs) expect(img.getAttribute('alt')!.length).toBeGreaterThan(10);
    const ill = el.querySelector('[data-testid="tool-thumbnails"] svg[role="img"]');
    expect(ill?.getAttribute('aria-label')).toContain('Illustration');
  });

  it('marks only the watermark tool, the infographic maker, the merge video tool and the video to GIF tool as free with no sign-in, and shows no usage numbers', () => {
    const el = setup();
    const free = Array.from(el.querySelectorAll('.pill.free')).map((p) => p.closest('[data-testid]')!.getAttribute('data-testid'));
    expect(free).toEqual(['tool-watermark', 'tool-infographic', 'tool-merge', 'tool-gif']);
    expect(el.textContent).not.toMatch(/\b\d[\d,.]*\+?\s*(users|creators|videos made|downloads)\b/i);
  });

  it('says what the infographic maker offers, from the same facts as its page, and links to its feature page', () => {
    const el = setup();
    const card = el.querySelector('[data-testid="tool-infographic"]')!;
    expect(card.textContent).toContain('20 templates');
    expect(card.textContent).toContain('English, Hindi, Gujarati and 10 more languages');
    expect(card.textContent).toContain('PNG, JPG, PDF download');
    expect(card.querySelector('a[href="/features/infographic-maker"]')).not.toBeNull();
    expect(el.querySelector('h1')!.textContent).toContain('Eight tools');
  });

  it('says what the merge video tool offers, from the same facts as its page, and links to its feature page', () => {
    const el = setup();
    const card = el.querySelector('[data-testid="tool-merge"]')!;
    expect(card.textContent).toContain('MP4, MOV, WebM video and JPG, PNG, WebP photos');
    expect(card.textContent).toContain('Up to 20 files and 10 minutes');
    expect(card.querySelector('a[href="/features/merge-video"]')).not.toBeNull();
  });

  it('says what the video to GIF tool offers, from the same facts as its page, and links to its feature page', () => {
    const el = setup();
    const card = el.querySelector('[data-testid="tool-gif"]')!;
    expect(card.textContent).toContain('MP4, MOV, WebM, MKV, M4V video');
    expect(card.textContent).toContain('Up to 20 seconds and 720 pixels wide');
    expect(card.textContent).toContain('5 to 15 frames per second, 0.5\u00d7 to 2\u00d7 speed');
    expect(card.querySelector('a[href="/features/video-to-gif"]')).not.toBeNull();
  });
  it('uses the shared public header and footer, with one h1', () => {
    const el = setup();
    expect(el.querySelector('app-public-header')).toBeTruthy();
    expect(el.querySelector('app-site-footer')).toBeTruthy();
    expect(el.querySelectorAll('h1').length).toBe(1);
  });
});
