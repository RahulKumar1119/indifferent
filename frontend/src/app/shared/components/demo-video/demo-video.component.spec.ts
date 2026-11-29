import { ComponentFixture, TestBed, fakeAsync, flush } from '@angular/core/testing';
import { DEMO_VIDEO, DemoVideoComponent } from './demo-video.component';

describe('DemoVideoComponent', () => {
  let fixture: ComponentFixture<DemoVideoComponent>;
  const root = () => fixture.nativeElement as HTMLElement;

  beforeEach(() => {
    fixture = TestBed.createComponent(DemoVideoComponent);
    fixture.detectChanges();
  });

  it('shows the poster and a play button, and no video element, until played', () => {
    expect(root().querySelector('video')).toBeNull();
    expect(root().querySelector('source')).toBeNull();
    const img = root().querySelector('img')!;
    expect(img.getAttribute('src')).toBe(DEMO_VIDEO.poster);
    expect(img.getAttribute('loading')).toBe('lazy');
    expect(root().querySelector('button.play')!.getAttribute('aria-label')).toContain('Play the Indifferent demo');
  });

  it('adds the video with the captions track only after a click', fakeAsync(() => {
    spyOn(HTMLMediaElement.prototype, 'play').and.returnValue(Promise.resolve());
    (root().querySelector('button.play') as HTMLButtonElement).click();
    fixture.detectChanges();
    const video = root().querySelector('video')!;
    expect(video.hasAttribute('controls')).toBeTrue();
    expect(video.getAttribute('poster')).toBe(DEMO_VIDEO.poster);
    expect(video.querySelector('source')!.getAttribute('src')).toBe(DEMO_VIDEO.src);
    const track = video.querySelector('track')!;
    expect(track.getAttribute('src')).toBe(DEMO_VIDEO.captions);
    expect(track.getAttribute('kind')).toBe('captions');
    expect(track.getAttribute('srclang')).toBe('en');
    expect(track.hasAttribute('default')).toBeTrue();
    expect(root().querySelector('button.play')).toBeNull();
    flush();
  }));

  it('keeps a transcript on the page as text', () => {
    const text = root().querySelector('details')!.textContent!;
    expect(text).toContain('Meet Indifferent.');
    expect(text).toContain('Try it for free at indifferent.fun.');
  });
});
