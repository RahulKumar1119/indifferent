import { ChangeDetectionStrategy, Component, ElementRef, inject, signal, viewChild } from '@angular/core';

export const DEMO_VIDEO = {
  src: '/video/indifferent-demo.mp4',
  poster: '/video/indifferent-demo-poster.jpg',
  captions: '/video/indifferent-demo.en.vtt',
  width: 1280,
  height: 720,
  durationLabel: '1:14',
} as const;

/**
 * The product demo: a 1:14 narrated overview of every tool. It shows the poster and a play
 * button, and fetches no video until the visitor presses play (preload is "none" until then,
 * and the <video> element does not exist before). Captions are a WebVTT track, on by default.
 * The transcript sits under the player as plain text, so the page has the words as well.
 *
 * The files are served from the site itself, so the Content-Security-Policy ('self') needs no change.
 */
@Component({
  selector: 'app-demo-video',
  standalone: true,
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [`
    :host { display: block; }
    figure { margin: 0; }
    .frame { position: relative; aspect-ratio: 16 / 9; width: 100%; overflow: hidden; border: 1px solid var(--color-rule); border-radius: var(--radius-surface); background: var(--color-paper-3); }
    .frame img, .frame video { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; display: block; }
    .frame video { background: #000; object-fit: contain; }
    .play { position: absolute; inset: 0; width: 100%; padding: 0; border: 0; background: transparent; cursor: pointer; display: grid; place-items: center; }
    .play .disc { display: grid; place-items: center; width: 4.5rem; height: 4.5rem; border-radius: 50%; background: var(--color-accent); color: var(--color-accent-ink); box-shadow: 0 8px 28px -8px color-mix(in oklab, var(--color-ink) 55%, transparent); transition: transform var(--dur-short) var(--ease-out); }
    .play:hover .disc { transform: scale(1.06); }
    .play:focus-visible { outline: 3px solid var(--color-focus); outline-offset: -3px; }
    .time { position: absolute; inset-inline-end: var(--space-sm); inset-block-end: var(--space-sm); padding: 2px 8px; border-radius: var(--radius-pill); background: color-mix(in oklab, var(--color-ink) 80%, transparent); color: var(--color-paper); font: 500 var(--type-xs)/1.6 var(--font-body); }
    figcaption { margin-top: var(--space-xs); font-size: var(--type-sm); color: var(--color-muted); }
    details { margin-top: var(--space-sm); font-size: var(--type-sm); color: var(--color-ink-2); }
    summary { cursor: pointer; min-height: 44px; display: flex; align-items: center; color: var(--color-ink); font-weight: 500; }
    summary:focus-visible { outline: 2px solid var(--color-focus); outline-offset: 2px; border-radius: var(--radius-control); }
    details p { margin: 0 0 var(--space-xs); max-width: 64ch; line-height: 1.55; }
    @media (prefers-reduced-motion: reduce) { .play .disc { transition: none; } .play:hover .disc { transform: none; } }
  `],
  template: `
    <figure>
      <div class="frame">
        @if (playing()) {
          <video #player controls playsinline preload="auto" [attr.poster]="d.poster" [attr.width]="d.width" [attr.height]="d.height" aria-label="Indifferent product demo">
            <source [src]="d.src" type="video/mp4" />
            <track kind="captions" [src]="d.captions" srclang="en" label="English" default />
            Your browser cannot play this video. <a [href]="d.src">Download it (MP4)</a>.
          </video>
        } @else {
          <img [src]="d.poster" [width]="d.width" [height]="d.height" alt="" loading="lazy" decoding="async" />
          <button type="button" class="play" (click)="play()" aria-label="Play the Indifferent demo video, 1 minute 14 seconds, with captions">
            <span class="disc" aria-hidden="true">
              <svg width="28" height="28" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M8 5.5v13a1 1 0 0 0 1.5.86l10.5-6.5a1 1 0 0 0 0-1.72L9.5 4.64A1 1 0 0 0 8 5.5Z"/></svg>
            </span>
          </button>
          <span class="time" aria-hidden="true">{{ d.durationLabel }}</span>
        }
      </div>
      <figcaption>A {{ d.durationLabel }} tour of every Indifferent tool, with narration and captions.</figcaption>
      <details>
        <summary>Read the transcript</summary>
        <p>Meet Indifferent. A free studio that turns text, stories and long videos into finished video.</p>
        <p>It all starts at indifferent.fun. Every tool is free during beta, with no credit card.</p>
        <p>For a quiz video, name your project and pick a design and a voice. Then upload a text file of questions. You get a full HD video with narration, with an answer reveal for every question.</p>
        <p>AI Shorts takes a video or audio file of up to one hour. A language model picks up to three strong moments, and each one becomes a vertical clip with captions burned in.</p>
        <p>Story to video plans your story into two to ten scenes, with stock footage from Pexels and Pixabay. You check every scene, then get a video with narration, up to ninety seconds long.</p>
        <p>Three more tools run right in your browser. A watermark tool, an infographic maker with twenty templates, and a video merger. Your files never leave your device.</p>
        <p>That is seven tools in one studio. No editing skills required. Try it for free at indifferent.fun.</p>
      </details>
    </figure>
  `,
})
export class DemoVideoComponent {
  protected readonly d = DEMO_VIDEO;
  protected readonly playing = signal(false);
  private readonly player = viewChild<ElementRef<HTMLVideoElement>>('player');
  private readonly host = inject(ElementRef<HTMLElement>);

  /** Swaps the poster for the player and starts it. A click is the gesture browsers need to allow sound. */
  protected play(): void {
    this.playing.set(true);
    // The <video> is added on the next render; start it once it is there.
    setTimeout(() => {
      const v = this.player()?.nativeElement;
      if (v) void v.play().catch(() => undefined);
      (this.host.nativeElement as HTMLElement).querySelector('video')?.focus();
    });
  }
}
