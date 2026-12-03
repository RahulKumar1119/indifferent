import { TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { provideHttpClientTesting } from '@angular/common/http/testing';
import { provideRouter } from '@angular/router';
import {
  LucideDownload, LucideFilm, LucideImage, LucideLock, LucidePlay, LucideShieldCheck, LucideTriangleAlert, LucideUpload, LucideUserX, provideLucideIcons,
} from '@lucide/angular';
import { VideoToGifComponent } from './video-to-gif.component';

// Decoding real video is checked in a real browser by e2e/video-to-gif-verification.mjs.
// Here the video is stood in for, and the page's own logic is checked.
describe('VideoToGifComponent', () => {
  let fetchSpy: jasmine.Spy;

  function create() {
    TestBed.configureTestingModule({
      imports: [VideoToGifComponent],
      providers: [
        provideRouter([]),
        provideHttpClient(),
        provideHttpClientTesting(),
        provideLucideIcons(LucideDownload, LucideFilm, LucideImage, LucideLock, LucidePlay, LucideShieldCheck, LucideTriangleAlert, LucideUpload, LucideUserX),
      ],
    });
    const fixture = TestBed.createComponent(VideoToGifComponent);
    fixture.detectChanges();
    return { fixture, cmp: fixture.componentInstance, el: fixture.nativeElement as HTMLElement };
  }

  /** A stand-in for an opened video: the page treats it like one the browser could not play. */
  function standIn(cmp: VideoToGifComponent, duration = 30, width = 1280, height = 720): void {
    const file = new File([new Uint8Array(1000)], 'holiday.mp4', { type: 'video/mp4' });
    cmp.video = { file, name: file.name, url: '', duration, width, height, playable: false };
    cmp.widths = [240, 320, 480, 720].filter((w) => w <= width);
    cmp.start = 0;
    cmp.end = 5;
  }

  const testid = (el: HTMLElement, id: string) => el.querySelector(`[data-testid="${id}"]`);

  beforeEach(() => {
    // The page must not send anything over the network on load or when a file is checked.
    fetchSpy = spyOn(window, 'fetch').and.callFake(() => Promise.reject(new Error('blocked in test')));
  });

  it('starts with the drop area and the privacy note, and loads no engine', () => {
    const { el } = create();
    expect(testid(el, 'upload')).toBeTruthy();
    expect(testid(el, 'local-note')?.textContent).toContain('never uploaded');
    expect(testid(el, 'make')).toBeNull();
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it('sets its title, description, canonical address and structured data', () => {
    create();
    expect(document.title).toBe('Video to GIF Converter: Free, No Upload | Indifferent');
    expect(document.querySelector('meta[name="description"]')?.getAttribute('content')).toContain('animated GIF');
    expect(document.querySelector('link[rel="canonical"]')?.getAttribute('href')).toBe('https://indifferent.fun/tools/video-to-gif/');
    const ld = JSON.parse(document.head.querySelector('script[type="application/ld+json"][data-seo-id="software-video-to-gif"]')!.textContent!);
    expect(ld.name).toBe('Indifferent Video to GIF Converter');
    expect(ld.offers.price).toBe('0');
  });

  it('refuses an unsupported file with a message, without loading anything', async () => {
    const { fixture, cmp, el } = create();
    await cmp.openFile(new File(['x'], 'notes.avi', { type: 'video/x-msvideo' }));
    fixture.detectChanges();
    expect(cmp.video).toBeNull();
    expect(testid(el, 'file-error')?.textContent).toContain('notes.avi is not a supported video');
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it('shows the file, the selection and what the GIF will be', () => {
    const { fixture, cmp, el } = create();
    standIn(cmp);
    fixture.detectChanges();
    expect(testid(el, 'file-info')?.textContent).toContain('holiday.mp4: 0:30.0, 1280×720');
    expect(testid(el, 'no-preview')).toBeTruthy();
    expect(testid(el, 'selection')?.textContent).toContain('Selected 0:05.0 of video, up to 0:20.0 at 1× speed');
    expect(testid(el, 'summary')?.textContent).toContain('480×270 pixels, 0:05.0 long, 75 frames');
    const pressed = [...el.querySelectorAll('[aria-pressed="true"]')].map((b) => b.textContent!.trim());
    expect(pressed).toEqual(['480 px', '15', '1×']);
  });

  it('changes the summary with width, frame rate and speed', () => {
    const { fixture, cmp, el } = create();
    standIn(cmp);
    fixture.detectChanges();
    const click = (label: string, text: string) =>
      ([...el.querySelectorAll(`[aria-labelledby="${label}"] button`)] as HTMLButtonElement[]).find((b) => b.textContent!.trim() === text)!.click();
    click('g-width-label', '320 px');
    click('g-fps-label', '10');
    click('g-speed-label', '2×');
    fixture.detectChanges();
    expect(testid(el, 'summary')?.textContent).toContain('320×180 pixels, 0:02.5 long, 25 frames');
  });

  it('reads typed times and keeps the end after the start', () => {
    const { cmp } = create();
    standIn(cmp, 30);
    const type = (fn: (e: Event) => void, value: string) => {
      const input = document.createElement('input');
      input.value = value;
      fn.call(cmp, { target: input } as unknown as Event);
      return input.value;
    };
    expect(type(cmp.typeStart, '0:12.5')).toBe('0:12.5');
    expect(cmp.start).toBe(12.5);
    expect(cmp.end).toBe(13.5);
    expect(type(cmp.typeEnd, 'nonsense')).toBe('0:13.5');
    expect(type(cmp.typeEnd, '99')).toBe('0:30.0');
    expect(cmp.end).toBe(30);
  });

  it('turns the button off and says why when the GIF would be too long', () => {
    const { fixture, cmp, el } = create();
    standIn(cmp, 60);
    cmp.end = 25;
    fixture.detectChanges();
    expect(testid(el, 'problem')?.textContent).toContain('up to 20 seconds');
    expect((testid(el, 'make') as HTMLButtonElement).disabled).toBeTrue();
    cmp.speed = 1.5;
    fixture.detectChanges();
    expect(testid(el, 'problem')).toBeNull();
    expect((testid(el, 'make') as HTMLButtonElement).disabled).toBeFalse();
  });

  it('shows progress with a cancel button while working, and says when it stopped', () => {
    const { fixture, cmp, el } = create();
    standIn(cmp);
    cmp.state = 'making';
    cmp.progress = 40;
    cmp.progressText = 'Choosing the colours, 40%.';
    fixture.detectChanges();
    expect(testid(el, 'make')).toBeNull();
    expect(el.querySelector('[role="progressbar"]')?.getAttribute('aria-valuenow')).toBe('40');
    expect(testid(el, 'progress-text')?.textContent).toContain('40%');
    expect(([...el.querySelectorAll('[aria-labelledby="g-width-label"] button')] as HTMLButtonElement[]).every((b) => b.disabled)).toBeTrue();
    cmp.state = 'idle';
    cmp.wasCancelled = true;
    fixture.detectChanges();
    expect(testid(el, 'cancelled')?.textContent).toContain('Nothing was made');
  });

  it('offers a retry after a failure', () => {
    const { fixture, cmp, el } = create();
    standIn(cmp);
    cmp.state = 'error';
    cmp.makeError = 'The GIF could not be made. Try a shorter clip, a smaller width or a lower frame rate.';
    fixture.detectChanges();
    expect(testid(el, 'make-error')?.textContent).toContain('could not be made');
    expect(testid(el, 'make')?.textContent).toContain('Try again');
  });

  it('shows the GIF with its size and a download link, and a note when it is large', () => {
    const { fixture, cmp, el } = create();
    standIn(cmp);
    cmp.state = 'done';
    cmp.result = { url: 'blob:x', name: 'holiday-0s.gif', bytes: 9 * 1024 * 1024, width: 480, height: 270, seconds: 5, fps: 15 };
    fixture.detectChanges();
    expect(testid(el, 'result-info')?.textContent).toContain('480×270, 0:05.0, 15 fps, 9.0 MB');
    expect(testid(el, 'download')?.getAttribute('download')).toBe('holiday-0s.gif');
    expect(testid(el, 'large-note')).toBeTruthy();
    expect(testid(el, 'make')?.textContent).toContain('Make the GIF again');
    cmp.result = { ...cmp.result, bytes: 400 * 1024 };
    fixture.detectChanges();
    expect(testid(el, 'large-note')).toBeNull();
  });

  it('clears everything on start over', () => {
    const { fixture, cmp, el } = create();
    standIn(cmp);
    cmp.startOver();
    fixture.detectChanges();
    expect(cmp.video).toBeNull();
    expect(testid(el, 'file-info')).toBeNull();
    expect(testid(el, 'local-note')).toBeTruthy();
  });

  it('has no em dashes in what it says', () => {
    const { fixture, cmp, el } = create();
    standIn(cmp);
    fixture.detectChanges();
    expect(el.textContent).not.toContain('—');
  });
});
