import { Component, ElementRef, OnDestroy, OnInit, ViewChild, inject } from '@angular/core';
import { DOCUMENT } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { LucideDynamicIcon } from '@lucide/angular';
import { PublicHeaderComponent } from '../../../shared/components/public-header/public-header.component';
import { SiteFooterComponent } from '../../../shared/components/site-footer/site-footer.component';
import { setJsonLd, setPageSeo } from '../../../shared/seo';
import { CancelledError, MergeEngine } from '../merge-video/merge-engine';
import {
  GIF_DEFAULT_FPS,
  GIF_DEFAULT_SPEED,
  GIF_DEFAULT_WIDTH,
  GIF_FPS,
  GIF_MAX_SECONDS,
  GIF_MAX_WIDTH,
  GIF_SPEEDS,
  GifOptions,
  buildGifArgs,
  buildPaletteArgs,
  defaultWidth,
  engineInputName,
  fileProblem,
  formatBytes,
  formatTime,
  gifFileName,
  heightFor,
  initialSelection,
  lastError,
  maxSelection,
  outputSeconds,
  parseProgressSeconds,
  parseTime,
  parseVideoInfo,
  selectionProblem,
  speedLabel,
  widthsFor,
} from './gif-plan';

export interface GifVideo {
  file: File;
  name: string;
  url: string;
  duration: number;
  width: number;
  height: number;
  /** False when this browser cannot play the file; FFmpeg read it instead. */
  playable: boolean;
}

export interface GifResult {
  url: string;
  name: string;
  bytes: number;
  width: number;
  height: number;
  seconds: number;
  fps: number;
}

type MakeState = 'idle' | 'loading' | 'making' | 'done' | 'error';

/** A GIF above this size gets a note on how to make it smaller. */
const LARGE_GIF_BYTES = 8 * 1024 * 1024;

@Component({
  selector: 'app-video-to-gif',
  standalone: true,
  imports: [FormsModule, RouterLink, LucideDynamicIcon, PublicHeaderComponent, SiteFooterComponent],
  styles: [`
    :host { display: block; }
    .page { background: var(--color-paper-2); color: var(--color-ink); font-family: var(--font-body); min-height: 100dvh; -webkit-font-smoothing: antialiased; }
    .wrap { width: min(80rem, 100%); margin-inline: auto; padding-inline: var(--space-md); }
    @media (min-width: 48rem) { .wrap { padding-inline: var(--space-xl); } }
    .hero { background: var(--color-paper); padding: calc(56px + var(--space-2xl)) 0 calc(var(--space-2xl) + var(--space-xl)); }
    h1 { margin: 0; font-family: var(--font-display); font-weight: 500; font-size: var(--type-display-s); line-height: 1; letter-spacing: var(--tracking-display); }
    h1 em { color: var(--color-accent-text); }
    .lead { margin: var(--space-sm) 0 0; max-width: 54ch; font-size: var(--type-lead); line-height: 1.45; color: var(--color-ink-2); }
    .facts { margin: var(--space-md) 0 0; padding: 0; list-style: none; display: flex; flex-wrap: wrap; gap: var(--space-xs) var(--space-lg); font-size: var(--type-sm); color: var(--color-ink-2); }
    .facts li { display: inline-flex; align-items: center; gap: var(--space-xs); }
    .facts svg { color: var(--color-accent-text); }
    .stage { margin-top: calc(-1 * var(--space-2xl)); position: relative; padding-bottom: var(--space-2xl); }
    .card { background: var(--color-paper); border: 1px solid var(--color-rule); border-radius: var(--radius-surface); box-shadow: 0 1px 2px color-mix(in oklab, var(--color-ink) 5%, transparent), 0 12px 32px -18px color-mix(in oklab, var(--color-ink) 28%, transparent); }
    .drop { display: flex; flex-direction: column; align-items: center; text-align: center; gap: var(--space-sm); padding: var(--space-xl) var(--space-lg); border: 2px dashed color-mix(in oklab, var(--color-ink) 22%, transparent); border-radius: calc(var(--radius-surface) - 4px); margin: var(--space-xs); cursor: pointer; }
    .drop:hover, .drop.over { border-color: var(--color-accent); background: color-mix(in oklab, var(--color-accent) 6%, var(--color-paper)); }
    .drop h2 { margin: 0; font-size: var(--type-xl); font-weight: 600; }
    .drop-icon { width: 3.5rem; height: 3.5rem; border-radius: 50%; display: inline-flex; align-items: center; justify-content: center; background: color-mix(in oklab, var(--color-accent) 12%, var(--color-paper)); color: var(--color-accent-text); }
    .muted { color: var(--color-muted); font-size: var(--type-sm); margin: 0; }
    .local { display: flex; align-items: flex-start; gap: var(--space-xs); padding: var(--space-sm) var(--space-md); border-radius: var(--radius-control); background: color-mix(in oklab, var(--color-positive) 9%, var(--color-paper)); font-size: var(--type-sm); line-height: 1.45; text-align: left; }
    .local svg { flex: none; margin-top: 2px; color: var(--color-positive); }
    .err { display: flex; gap: var(--space-xs); align-items: flex-start; font-size: var(--type-sm); font-weight: 500; margin: 0; }
    .err svg { flex: none; margin-top: 2px; color: var(--color-negative); }
    .editor { display: grid; gap: var(--space-md); align-items: start; margin-top: var(--space-md); }
    @media (min-width: 64rem) { .editor { grid-template-columns: minmax(0, 1fr) 22rem; gap: var(--space-lg); } .controls { position: sticky; top: calc(56px + var(--space-xl)); } }
    .panel { padding: var(--space-md); min-width: 0; display: flex; flex-direction: column; gap: var(--space-md); }
    .panel h2, .controls h2 { margin: 0; font-size: var(--type-lg); font-weight: 600; }
    .head { display: flex; align-items: baseline; justify-content: space-between; gap: var(--space-xs) var(--space-sm); flex-wrap: wrap; }
    .fileinfo { overflow-wrap: anywhere; }
    .screen { display: flex; align-items: center; justify-content: center; background: var(--color-paper-3); border-radius: var(--radius-control); min-height: 180px; padding: var(--space-xs); }
    .screen video, .screen img { display: block; max-width: 100%; max-height: 55vh; border-radius: 6px; background: #000; }
    .times { display: grid; gap: var(--space-md); }
    @media (min-width: 40rem) { .times { grid-template-columns: 1fr 1fr; } }
    .field { display: flex; flex-direction: column; gap: var(--space-2xs); min-width: 0; }
    .inline { display: flex; flex-wrap: wrap; gap: var(--space-xs); align-items: center; }
    .inline .ui-field { width: 7rem; min-height: 44px; font-variant-numeric: tabular-nums; }
    input[type='range'] { accent-color: var(--color-accent); min-height: 44px; width: 100%; }
    .controls { padding: var(--space-lg); display: flex; flex-direction: column; gap: var(--space-md); }
    .seg { display: flex; flex-wrap: wrap; gap: var(--space-2xs); }
    .opt { min-height: 44px; min-width: 44px; padding: 0 var(--space-sm); border-radius: var(--radius-control); border: 1px solid var(--color-rule); background: transparent; color: var(--color-ink); font: 600 var(--type-sm)/1 var(--font-body); cursor: pointer; flex: 1 1 auto; }
    .opt:hover { border-color: var(--color-ink-2); }
    .opt[aria-pressed='true'], .opt[aria-pressed='true']:hover { background: var(--color-ink); border-color: var(--color-ink); color: var(--color-paper); }
    .summary { margin: 0; padding: var(--space-sm) var(--space-md); border-radius: var(--radius-control); background: var(--color-paper-2); font-size: var(--type-sm); line-height: 1.5; }
    .make { padding-top: var(--space-md); border-top: 1px solid var(--color-rule); display: flex; flex-direction: column; gap: var(--space-sm); }
    .make .ui-btn { width: 100%; }
    .track { height: 8px; border-radius: var(--radius-pill); background: var(--color-paper-3); overflow: hidden; }
    .track div { height: 100%; background: var(--color-accent); border-radius: inherit; transition: width 0.2s; }
    .note { font-size: var(--type-sm); color: var(--color-ink-2); margin: 0; }
    .result { margin-top: var(--space-md); }
    .result-actions { display: flex; flex-wrap: wrap; gap: var(--space-sm); align-items: center; }
    .more { margin: var(--space-xl) 0 0; font-size: var(--type-sm); color: var(--color-ink-2); }
    .more a { display: inline-flex; align-items: center; min-height: 44px; }
  `],
  template: `
    <div class="page hm hm-on-light">
      <app-public-header />
      <header class="hero">
        <div class="wrap">
          <h1>Video to GIF, <em>in your browser.</em></h1>
          <p class="lead">Cut a few seconds from a video and turn them into an animated GIF. Free, with no sign-in.</p>
          <ul class="facts">
            <li><svg lucideIcon="lock" [size]="16" aria-hidden="true"></svg>Processed in your browser</li>
            <li><svg lucideIcon="user-x" [size]="16" aria-hidden="true"></svg>No account needed</li>
            <li><svg lucideIcon="film" [size]="16" aria-hidden="true"></svg>MP4, MOV, WebM, MKV, M4V</li>
          </ul>
        </div>
      </header>

      <main id="main" class="stage">
        <div class="wrap">
          <div class="card" data-testid="upload">
            <div class="drop" [class.over]="isDragOver" (click)="fileInput.click()" (dragover)="onDragOver($event)" (dragleave)="isDragOver = false" (drop)="onDrop($event)">
              <span class="drop-icon" aria-hidden="true"><svg lucideIcon="upload" [size]="24"></svg></span>
              <h2>{{ video ? 'Use a different video' : 'Drop a video here' }}</h2>
              <p class="muted">MP4, MOV, WebM, MKV or M4V, up to 500&nbsp;MB. A GIF can be up to {{ maxSeconds }} seconds long and {{ maxWidth }} pixels wide.</p>
              <button type="button" class="ui-btn ui-btn--primary" (click)="$event.stopPropagation(); fileInput.click()" [disabled]="busy">Choose a video</button>
              @if (!video) {
                <p class="local" data-testid="local-note">
                  <svg lucideIcon="shield-check" [size]="18" aria-hidden="true"></svg>
                  <span>Your video is processed in this browser tab and is never uploaded. Making a GIF downloads a processing engine of about 25&nbsp;MB the first time.</span>
                </p>
              }
            </div>
            <input #fileInput type="file" accept=".mp4,.mov,.webm,.mkv,.m4v,video/mp4,video/quicktime,video/webm,video/x-matroska,video/x-m4v" (change)="onFileSelected($event)" aria-label="Choose a video to turn into a GIF" hidden />
          </div>
          @if (reading) {
            <p class="note" role="status" style="margin-top: var(--space-sm)" data-testid="reading">{{ reading }}</p>
          }
          @if (fileError) {
            <p class="err" role="alert" data-testid="file-error" style="margin-top: var(--space-sm)"><svg lucideIcon="triangle-alert" [size]="16" aria-hidden="true"></svg><span>{{ fileError }}</span></p>
          }

          @if (video) {
            <div class="editor">
              <div style="display: flex; flex-direction: column; gap: var(--space-md); min-width: 0">
                <section class="card panel" aria-labelledby="g-clip">
                  <div class="head">
                    <h2 id="g-clip">Choose the part to keep</h2>
                    <span class="muted fileinfo" data-testid="file-info">{{ video.name }}: {{ time(video.duration) }}, {{ video.width }}&times;{{ video.height }}, {{ bytes(video.file.size) }}</span>
                  </div>
                  @if (video.playable) {
                    <div class="screen">
                      <video #player [src]="video.url" controls playsinline muted preload="auto" (timeupdate)="onTimeUpdate()" aria-label="The video you chose"></video>
                    </div>
                  } @else {
                    <p class="note" data-testid="no-preview">This browser cannot play this video, so there is no preview. It can still be made into a GIF: enter the start and end times below.</p>
                  }

                  <div class="times">
                    <div class="field">
                      <label class="ui-label" for="g-start">Start</label>
                      <input id="g-start" type="range" min="0" [max]="video.duration" step="0.1" [ngModel]="start" (ngModelChange)="setStart($event)" [attr.aria-valuetext]="time(start)" />
                      <div class="inline">
                        <input class="ui-field" type="text" inputmode="decimal" [value]="time(start)" (change)="typeStart($event)" aria-label="Start time, in minutes and seconds" data-testid="start-text" />
                        @if (video.playable) {
                          <button type="button" class="ui-btn ui-btn--secondary" (click)="startHere()">Use current time</button>
                        }
                      </div>
                    </div>
                    <div class="field">
                      <label class="ui-label" for="g-end">End</label>
                      <input id="g-end" type="range" min="0" [max]="video.duration" step="0.1" [ngModel]="end" (ngModelChange)="setEnd($event)" [attr.aria-valuetext]="time(end)" />
                      <div class="inline">
                        <input class="ui-field" type="text" inputmode="decimal" [value]="time(end)" (change)="typeEnd($event)" aria-label="End time, in minutes and seconds" data-testid="end-text" />
                        @if (video.playable) {
                          <button type="button" class="ui-btn ui-btn--secondary" (click)="endHere()">Use current time</button>
                        }
                      </div>
                    </div>
                  </div>
                  <div class="inline">
                    @if (video.playable) {
                      <button type="button" class="ui-btn ui-btn--secondary" (click)="playSelection()" data-testid="play-selection">
                        <svg lucideIcon="play" [size]="16" aria-hidden="true"></svg>Play the selection
                      </button>
                    }
                    <span class="muted" data-testid="selection">Selected {{ time(end - start) }} of video, up to {{ time(maxSelection) }} at {{ speedText(speed) }} speed.</span>
                  </div>
                </section>

                @if (result) {
                  <section class="card panel result" aria-labelledby="g-result" data-testid="result">
                    <div class="head">
                      <h2 id="g-result" tabindex="-1" #resultHeading>Your GIF</h2>
                      <span class="muted" data-testid="result-info">{{ result.width }}&times;{{ result.height }}, {{ time(result.seconds) }}, {{ result.fps }} fps, {{ bytes(result.bytes) }}</span>
                    </div>
                    <div class="screen"><img [src]="result.url" [width]="result.width" [height]="result.height" [alt]="'The GIF you made, ' + result.width + ' by ' + result.height + ' pixels'" data-testid="result-gif" /></div>
                    @if (result.bytes > largeGif) {
                      <p class="note" data-testid="large-note">This GIF is large, so it may load slowly where you share it. A smaller width, a lower frame rate or a shorter clip makes a smaller file.</p>
                    }
                    <div class="result-actions">
                      <a class="ui-btn ui-btn--primary" [href]="result.url" [attr.download]="result.name" data-testid="download">
                        <svg lucideIcon="download" [size]="16" aria-hidden="true"></svg>Download GIF
                      </a>
                      <span class="muted">{{ result.name }}</span>
                    </div>
                  </section>
                }
              </div>

              <section class="card controls" aria-labelledby="g-settings">
                <h2 id="g-settings">GIF settings</h2>
                <div class="field">
                  <span class="ui-label" id="g-width-label">Width</span>
                  <div class="seg" role="group" aria-labelledby="g-width-label">
                    @for (w of widths; track w) {
                      <button type="button" class="opt" (click)="width = w" [attr.aria-pressed]="width === w" [disabled]="busy">{{ w }} px</button>
                    }
                  </div>
                </div>
                <div class="field">
                  <span class="ui-label" id="g-fps-label">Frames per second</span>
                  <div class="seg" role="group" aria-labelledby="g-fps-label">
                    @for (f of fpsOptions; track f) {
                      <button type="button" class="opt" (click)="fps = f" [attr.aria-pressed]="fps === f" [disabled]="busy">{{ f }}</button>
                    }
                  </div>
                </div>
                <div class="field">
                  <span class="ui-label" id="g-speed-label">Speed</span>
                  <div class="seg" role="group" aria-labelledby="g-speed-label">
                    @for (s of speeds; track s) {
                      <button type="button" class="opt" (click)="setSpeed(s)" [attr.aria-pressed]="speed === s" [disabled]="busy">{{ speedText(s) }}</button>
                    }
                  </div>
                </div>
                <p class="summary" data-testid="summary">{{ width }}&times;{{ outHeight }} pixels, {{ time(gifSeconds) }} long, {{ frames }} frames. It loops forever and has no sound.</p>

                @if (problem) {
                  <p class="err" role="alert" data-testid="problem"><svg lucideIcon="triangle-alert" [size]="16" aria-hidden="true"></svg><span>{{ problem }}</span></p>
                }
                @if (makeError) {
                  <p class="err" role="alert" data-testid="make-error"><svg lucideIcon="triangle-alert" [size]="16" aria-hidden="true"></svg><span>{{ makeError }}</span></p>
                }

                <div class="make">
                  @if (busy) {
                    <div class="track" role="progressbar" aria-label="GIF progress" aria-valuemin="0" aria-valuemax="100" [attr.aria-valuenow]="progress"><div [style.width.%]="progress"></div></div>
                    <p class="note" role="status" data-testid="progress-text">{{ progressText }}</p>
                    <button type="button" class="ui-btn ui-btn--secondary" (click)="cancel()" data-testid="cancel">Cancel</button>
                  } @else {
                    <button type="button" class="ui-btn ui-btn--primary" (click)="makeGif()" [disabled]="!!problem" data-testid="make">
                      <svg lucideIcon="image" [size]="16" aria-hidden="true"></svg>{{ state === 'error' ? 'Try again' : result ? 'Make the GIF again' : 'Make the GIF' }}
                    </button>
                  }
                  @if (state === 'idle' && wasCancelled) {
                    <p class="note" role="status" data-testid="cancelled">Stopped. Nothing was made.</p>
                  }
                  <button type="button" class="ui-btn ui-btn--quiet" (click)="startOver()" [disabled]="busy">Start over</button>
                </div>
              </section>
            </div>
          }

          <p class="more">To join several clips first, <a routerLink="/tools/merge-video">merge your videos</a>. For more free tools, see <a routerLink="/tools">all tools</a>.</p>
        </div>
      </main>
      <app-site-footer />
    </div>
  `,
})
export class VideoToGifComponent implements OnInit, OnDestroy {
  private readonly document = inject(DOCUMENT);
  private readonly engine = new MergeEngine();

  @ViewChild('player') player?: ElementRef<HTMLVideoElement>;
  @ViewChild('resultHeading') resultHeading?: ElementRef<HTMLElement>;

  readonly maxSeconds = GIF_MAX_SECONDS;
  readonly maxWidth = GIF_MAX_WIDTH;
  readonly fpsOptions = GIF_FPS;
  readonly speeds = GIF_SPEEDS;
  readonly largeGif = LARGE_GIF_BYTES;

  video: GifVideo | null = null;
  start = 0;
  end = 0;
  width: number = GIF_DEFAULT_WIDTH;
  fps: number = GIF_DEFAULT_FPS;
  speed: number = GIF_DEFAULT_SPEED;
  widths: number[] = [];

  isDragOver = false;
  reading = '';
  fileError = '';

  state: MakeState = 'idle';
  makeError = '';
  progress = 0;
  progressText = '';
  wasCancelled = false;
  result: GifResult | null = null;

  private cancelled = false;
  private startedAt = 0;
  private stopAt = -1;
  private openToken = 0;

  ngOnInit(): void {
    setPageSeo(this.document, {
      title: 'Video to GIF Converter: Free, No Upload | Indifferent',
      description: 'Turn part of a video into an animated GIF. Pick the start and end, the width, the frame rate and the speed. Free, private, processed in your browser.',
      canonical: 'https://indifferent.fun/tools/video-to-gif/',
    });
    setJsonLd(this.document, 'software-video-to-gif', {
      '@context': 'https://schema.org',
      '@type': 'SoftwareApplication',
      name: 'Indifferent Video to GIF Converter',
      url: 'https://indifferent.fun/tools/video-to-gif/',
      applicationCategory: 'MultimediaApplication',
      operatingSystem: 'Web',
      description: 'Make an animated GIF from part of a video, in your browser. Nothing is uploaded.',
      offers: { '@type': 'Offer', price: '0', priceCurrency: 'USD', description: 'Free, no account' },
      featureList: [
        'MP4, MOV, WebM, MKV and M4V video',
        `GIFs up to ${GIF_MAX_SECONDS} seconds and 720 pixels wide`,
        '5 to 15 frames per second, 0.5x to 2x speed',
        'Runs entirely in the browser',
      ],
    });
  }

  ngOnDestroy(): void {
    this.engine.cancel();
    if (this.video) URL.revokeObjectURL(this.video.url);
    if (this.result) URL.revokeObjectURL(this.result.url);
  }

  // ----------------------------------------------------------------- derived

  get busy(): boolean {
    return this.state === 'loading' || this.state === 'making';
  }
  get options(): GifOptions {
    return { start: this.start, end: this.end, width: this.width, fps: this.fps, speed: this.speed };
  }
  get problem(): string {
    return this.video ? selectionProblem(this.options, this.video.duration) : '';
  }
  get gifSeconds(): number {
    return outputSeconds(this.options);
  }
  get frames(): number {
    return Math.max(1, Math.ceil(this.gifSeconds * this.fps));
  }
  get outHeight(): number {
    return this.video ? heightFor(this.width, this.video.width, this.video.height) : 0;
  }
  get maxSelection(): number {
    return maxSelection(this.speed);
  }

  time(s: number): string {
    return formatTime(s);
  }
  bytes(n: number): string {
    return formatBytes(n);
  }
  speedText(s: number): string {
    return speedLabel(s);
  }

  // --------------------------------------------------------------- the file

  onDragOver(e: DragEvent): void {
    e.preventDefault();
    if (!this.busy) this.isDragOver = true;
  }

  onDrop(e: DragEvent): void {
    e.preventDefault();
    this.isDragOver = false;
    const file = e.dataTransfer?.files?.[0];
    if (file && !this.busy) void this.openFile(file);
  }

  onFileSelected(e: Event): void {
    const input = e.target as HTMLInputElement;
    const file = input.files?.[0];
    input.value = '';
    if (file && !this.busy) void this.openFile(file);
  }

  async openFile(file: File): Promise<void> {
    this.fileError = '';
    const problem = fileProblem(file);
    if (problem) {
      this.fileError = problem;
      return;
    }
    const token = ++this.openToken;
    this.reading = 'Reading the video.';
    const url = URL.createObjectURL(file);
    let info = await this.readInBrowser(url);
    let playable = !!info;
    if (!info) {
      this.reading = 'This browser cannot play this video. Reading it with the processing engine instead, which downloads about 25 MB the first time.';
      info = await this.readWithEngine(file);
      playable = false;
    }
    if (token !== this.openToken) {
      URL.revokeObjectURL(url);
      return;
    }
    this.reading = '';
    if (!info) {
      URL.revokeObjectURL(url);
      this.fileError = `${file.name} could not be read. It may be damaged, or its format may not be supported.`;
      return;
    }
    this.clearVideo();
    this.video = { file, name: file.name, url, playable, ...info };
    this.widths = widthsFor(info.width);
    this.width = defaultWidth(info.width);
    ({ start: this.start, end: this.end } = initialSelection(info.duration));
  }

  /** Length and size from the browser's own player, or null when it cannot play the file. */
  private readInBrowser(url: string): Promise<{ duration: number; width: number; height: number } | null> {
    return new Promise((resolve) => {
      const v = this.document.createElement('video');
      v.muted = true;
      v.preload = 'metadata';
      const done = (value: { duration: number; width: number; height: number } | null): void => {
        window.clearTimeout(timer);
        v.removeAttribute('src');
        v.load();
        resolve(value);
      };
      const timer = window.setTimeout(() => done(null), 15000);
      v.onerror = () => done(null);
      v.onloadedmetadata = () => {
        const ok = isFinite(v.duration) && v.duration > 0 && v.videoWidth > 0 && v.videoHeight > 0;
        done(ok ? { duration: v.duration, width: v.videoWidth, height: v.videoHeight } : null);
      };
      v.src = url;
    });
  }

  /** Asks FFmpeg what the file is. It exits with an error because no output is named, which is expected. */
  private async readWithEngine(file: File): Promise<{ duration: number; width: number; height: number } | null> {
    try {
      const name = engineInputName(file);
      const probed = await this.engine.run([{ name, data: file }], ['-hide_banner', '-i', name]);
      return parseVideoInfo(probed.log);
    } catch {
      return null;
    }
  }

  private clearVideo(): void {
    if (this.video) URL.revokeObjectURL(this.video.url);
    if (this.result) URL.revokeObjectURL(this.result.url);
    this.video = null;
    this.result = null;
    this.state = 'idle';
    this.makeError = '';
    this.wasCancelled = false;
    this.stopAt = -1;
  }

  startOver(): void {
    if (this.busy) return;
    this.openToken++;
    this.reading = '';
    this.fileError = '';
    this.clearVideo();
  }

  // -------------------------------------------------------------- trimming

  private clamp(t: number): number {
    const d = this.video?.duration ?? 0;
    return Math.round(Math.min(Math.max(0, t), d) * 100) / 100;
  }

  setStart(value: unknown): void {
    const t = Number(value);
    if (!isFinite(t)) return;
    this.start = this.clamp(t);
    if (this.end <= this.start) this.end = this.clamp(this.start + Math.min(1, this.maxSelection));
    this.seek(this.start);
  }

  setEnd(value: unknown): void {
    const t = Number(value);
    if (!isFinite(t)) return;
    this.end = this.clamp(t);
    if (this.end <= this.start) this.start = this.clamp(this.end - Math.min(1, this.maxSelection));
    this.seek(this.end);
  }

  typeStart(e: Event): void {
    const input = e.target as HTMLInputElement;
    const t = parseTime(input.value);
    if (isFinite(t)) this.setStart(t);
    input.value = this.time(this.start);
  }

  typeEnd(e: Event): void {
    const input = e.target as HTMLInputElement;
    const t = parseTime(input.value);
    if (isFinite(t)) this.setEnd(t);
    input.value = this.time(this.end);
  }

  startHere(): void {
    const v = this.player?.nativeElement;
    if (v) this.setStart(v.currentTime);
  }

  endHere(): void {
    const v = this.player?.nativeElement;
    if (v) this.setEnd(v.currentTime);
  }

  setSpeed(s: number): void {
    this.speed = s;
  }

  playSelection(): void {
    const v = this.player?.nativeElement;
    if (!v) return;
    this.stopAt = this.end;
    v.currentTime = this.start;
    void v.play().catch(() => undefined);
  }

  onTimeUpdate(): void {
    const v = this.player?.nativeElement;
    if (v && this.stopAt >= 0 && v.currentTime >= this.stopAt) {
      v.pause();
      this.stopAt = -1;
    }
  }

  private seek(t: number): void {
    const v = this.player?.nativeElement;
    if (!v) return;
    this.stopAt = -1;
    v.pause();
    v.currentTime = t;
  }

  // ------------------------------------------------------------ making it

  cancel(): void {
    this.cancelled = true;
    this.engine.cancel();
  }

  async makeGif(): Promise<void> {
    const video = this.video;
    if (!video || this.problem || this.busy) return;
    this.player?.nativeElement.pause();
    const o = this.options;
    const total = outputSeconds(o);
    this.cancelled = false;
    this.wasCancelled = false;
    this.makeError = '';
    this.progress = 0;
    this.state = 'loading';
    this.progressText = 'Loading the processing engine. This takes a moment the first time.';
    try {
      await this.engine.ensure();
      this.throwIfCancelled();
      const input = engineInputName(video.file);
      this.state = 'making';
      this.startedAt = Date.now();
      this.progressText = 'Choosing the colours.';
      const pass1 = await this.engine.run([{ name: input, data: video.file }], buildPaletteArgs(o, input), 'palette.png', (line) => this.onLine(line, total, 0));
      this.throwIfCancelled();
      if (pass1.status !== 0 || !pass1.output?.byteLength) {
        throw new Error(lastError(pass1.log) || `the engine stopped with code ${pass1.status}`);
      }
      this.progressText = 'Drawing the frames.';
      const pass2 = await this.engine.run(
        [{ name: input, data: video.file }, { name: 'palette.png', data: pass1.output }],
        buildGifArgs(o, input),
        'out.gif',
        (line) => this.onLine(line, total, 1),
      );
      this.throwIfCancelled();
      if (pass2.status !== 0 || !pass2.output?.byteLength) {
        throw new Error(lastError(pass2.log) || `the engine stopped with code ${pass2.status}`);
      }
      const data = pass2.output;
      const buf = data.buffer.slice(data.byteOffset, data.byteOffset + data.byteLength) as ArrayBuffer;
      if (this.result) URL.revokeObjectURL(this.result.url);
      this.result = {
        url: URL.createObjectURL(new Blob([buf], { type: 'image/gif' })),
        name: gifFileName(video.name, o.start),
        bytes: buf.byteLength,
        width: o.width,
        height: heightFor(o.width, video.width, video.height),
        seconds: total,
        fps: o.fps,
      };
      this.progress = 100;
      this.state = 'done';
      setTimeout(() => this.resultHeading?.nativeElement.focus());
    } catch (err) {
      if (this.cancelled || err instanceof CancelledError) {
        this.state = 'idle';
        this.wasCancelled = true;
      } else {
        const detail = err instanceof Error ? err.message : String(err);
        this.state = 'error';
        this.makeError = `The GIF could not be made${detail ? ` (${detail.slice(0, 140)})` : ''}. Try a shorter clip, a smaller width or a lower frame rate.`;
      }
    }
  }

  private throwIfCancelled(): void {
    if (this.cancelled) throw new CancelledError();
  }

  /** Each pass is half of the bar: both read every frame of the clip. */
  private onLine(line: string, total: number, pass: 0 | 1): void {
    const t = parseProgressSeconds(line);
    if (t === null || total <= 0) return;
    const ratio = Math.min(0.99, (pass + Math.min(1, t / total)) / 2);
    this.progress = Math.round(ratio * 100);
    const elapsed = (Date.now() - this.startedAt) / 1000;
    const step = pass === 0 ? 'Choosing the colours' : 'Drawing the frames';
    this.progressText =
      ratio > 0.05 && elapsed > 3
        ? `${step}, ${this.progress}%. About ${formatTime((elapsed / ratio) * (1 - ratio)).replace(/\.\d$/, '')} left.`
        : `${step}, ${this.progress}%.`;
  }
}
