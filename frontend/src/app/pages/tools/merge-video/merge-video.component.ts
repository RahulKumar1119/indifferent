import { Component, ElementRef, OnDestroy, OnInit, ViewChild, inject } from '@angular/core';
import { CommonModule, DOCUMENT } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { LucideDynamicIcon } from '@lucide/angular';
import { PublicHeaderComponent } from '../../../shared/components/public-header/public-header.component';
import { SiteFooterComponent } from '../../../shared/components/site-footer/site-footer.component';
import { setJsonLd, setPageSeo } from '../../../shared/seo';
import { CancelledError, EngineFile, MergeEngine } from './merge-engine';
import {
  CROSSFADE_SECONDS,
  Fit,
  MAX_FILES,
  MAX_TOTAL_BYTES,
  PHOTO_DEFAULT_SECONDS,
  PHOTO_MAX_SECONDS,
  PHOTO_MIN_SECONDS,
  PlanClip,
  Probe,
  Resolution,
  SHAPES,
  Shape,
  buildConvert,
  buildFastJoin,
  canFastJoin,
  effectiveCrossfade,
  fileExtension,
  formatClock,
  limitMessage,
  moveItem,
  outputSeconds,
  outputSize,
  parseProbes,
  parseProgressSeconds,
} from './merge-plan';

export interface MergeItem {
  id: number;
  kind: 'video' | 'image';
  file: File;
  name: string;
  url: string;
  /** Natural length of a video, or the chosen length of a photo, in seconds. */
  duration: number;
  width: number;
  height: number;
  thumb: string;
  image?: HTMLImageElement;
}

type ExportState = 'idle' | 'loading' | 'rendering' | 'done' | 'error';

const VIDEO_TYPES = ['video/mp4', 'video/quicktime', 'video/webm'];
const IMAGE_TYPES = ['image/jpeg', 'image/png', 'image/webp'];
/** Photos are flattened to PNG before FFmpeg sees them, so a long side beyond this adds memory and no quality. */
const PHOTO_MAX_SIDE = 2560;

/** The last line of an FFmpeg log that looks like an error, for the message shown when a join fails. */
function lastError(log: string): string {
  const lines = log.split('\n').filter((l) => /error|invalid|failed|cannot|no such/i.test(l));
  return lines[lines.length - 1]?.trim() ?? '';
}

@Component({
  selector: 'app-merge-video',
  standalone: true,
  imports: [CommonModule, FormsModule, LucideDynamicIcon, PublicHeaderComponent, SiteFooterComponent],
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
    .err { color: var(--color-negative); font-size: var(--type-sm); font-weight: 500; margin: 0; }
    .editor { display: grid; gap: var(--space-md); align-items: start; margin-top: var(--space-md); }
    @media (min-width: 64rem) { .editor { grid-template-columns: minmax(0, 1fr) 22rem; gap: var(--space-lg); } .controls { position: sticky; top: calc(56px + var(--space-xl)); } }
    .panel { padding: var(--space-md); min-width: 0; display: flex; flex-direction: column; gap: var(--space-md); }
    .panel h2 { margin: 0; font-size: var(--type-lg); font-weight: 600; }
    .head { display: flex; align-items: center; justify-content: space-between; gap: var(--space-sm); flex-wrap: wrap; }
    .clips { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: var(--space-xs); }
    .clip { display: flex; align-items: center; gap: var(--space-xs); padding: var(--space-xs); border: 1px solid var(--color-rule); border-radius: var(--radius-control); background: var(--color-paper); }
    .clip.dragging { opacity: 0.5; }
    .clip.target { border-color: var(--color-accent); }
    .grip { cursor: grab; color: var(--color-muted); flex: none; display: inline-flex; }
    .thumb { width: 64px; height: 44px; flex: none; border-radius: 6px; background: var(--color-paper-3) center / cover no-repeat; }
    .meta { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 2px; }
    .meta strong { font-size: var(--type-sm); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .meta span { font-size: var(--type-xs); color: var(--color-muted); }
    .iconbtn { width: 44px; height: 44px; flex: none; border-radius: var(--radius-control); border: 1px solid transparent; background: transparent; color: var(--color-ink-2); cursor: pointer; display: inline-flex; align-items: center; justify-content: center; }
    .iconbtn:hover:not(:disabled) { background: var(--color-paper-3); color: var(--color-ink); }
    .iconbtn:disabled { opacity: 0.35; cursor: default; }
    .secs { width: 4.5rem; min-height: 44px; }
    .stagebox { display: flex; align-items: center; justify-content: center; background: var(--color-paper-3); border-radius: var(--radius-control); min-height: 200px; padding: var(--space-xs); }
    canvas { max-width: 100%; max-height: 50vh; border-radius: 6px; background: #000; }
    .player { display: flex; align-items: center; gap: var(--space-sm); }
    input[type='range'] { accent-color: var(--color-accent); min-height: 44px; flex: 1; min-width: 0; }
    .controls { padding: var(--space-lg); display: flex; flex-direction: column; gap: var(--space-md); }
    .field { display: flex; flex-direction: column; gap: var(--space-2xs); }
    .seg { display: flex; flex-wrap: wrap; gap: var(--space-2xs); }
    .opt { min-height: 44px; padding: 0 var(--space-sm); border-radius: var(--radius-control); border: 1px solid var(--color-rule); background: transparent; color: var(--color-ink); font: 600 var(--type-sm)/1 var(--font-body); cursor: pointer; flex: 1 1 auto; }
    .opt:hover { border-color: var(--color-ink-2); }
    .opt[aria-pressed='true'] { background: var(--color-ink); border-color: var(--color-ink); color: var(--color-paper); }
    .row { display: flex; align-items: center; gap: var(--space-sm); }
    .val { min-width: 3rem; text-align: right; font-size: var(--type-xs); font-weight: 600; color: var(--color-accent-text); font-variant-numeric: lining-nums tabular-nums; }
    .check { display: flex; align-items: center; gap: var(--space-xs); min-height: 44px; font-size: var(--type-sm); }
    .check input { width: 20px; height: 20px; accent-color: var(--color-accent); }
    .export { padding-top: var(--space-md); border-top: 1px solid var(--color-rule); display: flex; flex-direction: column; gap: var(--space-sm); }
    .export .ui-btn { width: 100%; }
    .track { height: 8px; border-radius: var(--radius-pill); background: var(--color-paper-3); overflow: hidden; }
    .track div { height: 100%; background: var(--color-accent); border-radius: inherit; }
    .note { font-size: var(--type-sm); color: var(--color-ink-2); margin: 0; }
  `],
  template: `
    <div class="page hm hm-on-light">
      <app-public-header />
      <header class="hero">
        <div class="wrap">
          <h1>Merge videos <em>and photos.</em></h1>
          <p class="lead">Join clips and photos into one video, in any order. Free, with no sign-in.</p>
          <ul class="facts">
            <li><svg lucideIcon="lock" [size]="16" aria-hidden="true"></svg>Processed in your browser</li>
            <li><svg lucideIcon="user-x" [size]="16" aria-hidden="true"></svg>No account needed</li>
            <li><svg lucideIcon="film" [size]="16" aria-hidden="true"></svg>MP4, MOV, WebM, JPG, PNG, WebP</li>
          </ul>
        </div>
      </header>

      <main id="main" class="stage">
        <div class="wrap">
          <div class="card" data-testid="upload">
            <div class="drop" [class.over]="isDragOver" (click)="mediaInput.click()" (dragover)="onDragOver($event)" (dragleave)="isDragOver = false" (drop)="onDrop($event)">
              <span class="drop-icon" aria-hidden="true"><svg lucideIcon="upload" [size]="24"></svg></span>
              <h2>{{ items.length ? 'Add more videos or photos' : 'Drop videos and photos here' }}</h2>
              <p class="muted">MP4, MOV or WebM video, JPG, PNG or WebP photos. Up to 20 files, 500&nbsp;MB in total, 10 minutes of video.</p>
              <button type="button" class="ui-btn ui-btn--primary" (click)="$event.stopPropagation(); mediaInput.click()">Choose files</button>
              @if (!items.length) {
                <p class="local" data-testid="local-note">
                  <svg lucideIcon="shield-check" [size]="18" aria-hidden="true"></svg>
                  <span>Your files are processed in this browser tab and are never uploaded. Joining downloads a processing engine of about 30&nbsp;MB the first time.</span>
                </p>
              }
            </div>
            <input #mediaInput type="file" multiple accept="video/mp4,video/quicktime,video/webm,image/jpeg,image/png,image/webp" (change)="onFilesSelected($event)" aria-label="Choose videos and photos to join" hidden />
          </div>
          @if (addError) {
            <p class="err" role="alert" data-testid="add-error" style="margin-top: var(--space-sm)">{{ addError }}</p>
          }

          @if (items.length) {
            <div class="editor">
              <div style="display: flex; flex-direction: column; gap: var(--space-md); min-width: 0">
                <section class="card panel" aria-labelledby="mv-clips">
                  <div class="head">
                    <h2 id="mv-clips">Clips in order</h2>
                    <span class="muted" data-testid="summary">{{ items.length }} {{ items.length === 1 ? 'file' : 'files' }}, about {{ clock(totalSeconds) }} long</span>
                  </div>
                  <ol class="clips" data-testid="clips">
                    @for (it of items; track it.id; let i = $index) {
                      <li class="clip" [class.dragging]="dragIndex === i" [class.target]="dropIndex === i && dragIndex !== i" draggable="true"
                        (dragstart)="onItemDragStart($event, i)" (dragover)="onItemDragOver($event, i)" (drop)="onItemDrop($event, i)" (dragend)="onItemDragEnd()">
                        <span class="grip" aria-hidden="true"><svg lucideIcon="grip-vertical" [size]="18"></svg></span>
                        <span class="thumb" [style.background-image]="it.thumb ? 'url(' + it.thumb + ')' : 'none'" aria-hidden="true"></span>
                        <span class="meta">
                          <strong>{{ it.name }}</strong>
                          <span>{{ it.kind === 'video' ? 'Video' : 'Photo' }}, {{ it.width }}&times;{{ it.height }}@if (it.kind === 'video') {, {{ clock(it.duration) }}}</span>
                        </span>
                        @if (it.kind === 'image') {
                          <label class="muted" [attr.for]="'secs-' + it.id" style="flex: none">Seconds</label>
                          <input [id]="'secs-' + it.id" class="ui-field secs" type="number" [min]="photoMin" [max]="photoMax" step="1" [ngModel]="it.duration" (ngModelChange)="setPhotoSeconds(it, $event)" [attr.aria-label]="'Seconds on screen for ' + it.name" />
                        }
                        <button type="button" class="iconbtn" (click)="move(i, i - 1)" [disabled]="i === 0" [attr.aria-label]="'Move ' + it.name + ' up'"><svg lucideIcon="chevron-up" [size]="18" aria-hidden="true"></svg></button>
                        <button type="button" class="iconbtn" (click)="move(i, i + 1)" [disabled]="i === items.length - 1" [attr.aria-label]="'Move ' + it.name + ' down'"><svg lucideIcon="chevron-down" [size]="18" aria-hidden="true"></svg></button>
                        <button type="button" class="iconbtn" (click)="remove(i)" [attr.aria-label]="'Remove ' + it.name"><svg lucideIcon="trash-2" [size]="18" aria-hidden="true"></svg></button>
                      </li>
                    }
                  </ol>
                </section>

                <section class="card panel" aria-label="Preview">
                  <div class="head">
                    <h2>Preview</h2>
                    <span class="muted">Changes between clips are approximate here. The download is exact.</span>
                  </div>
                  <div class="stagebox"><canvas #previewCanvas role="img" aria-label="Preview of the joined video"></canvas></div>
                  <div class="player">
                    <button type="button" class="ui-btn ui-btn--secondary" style="padding: 0; width: 44px; flex: none" (click)="togglePlay()" [attr.aria-label]="playing ? 'Pause preview' : 'Play preview'">
                      <svg [lucideIcon]="playing ? 'pause' : 'play'" [size]="18" aria-hidden="true"></svg>
                    </button>
                    <input type="range" min="0" [max]="previewLength" step="0.1" [ngModel]="previewTime" (ngModelChange)="scrubTo($event)" aria-label="Preview position" />
                    <span class="ui-hint" style="flex: none; font-variant-numeric: tabular-nums">{{ clock(previewTime) }} / {{ clock(previewLength) }}</span>
                  </div>
                  <video #pv hidden playsinline preload="auto" (seeked)="drawPreview()" (loadeddata)="drawPreview()"></video>
                  <audio #pa hidden loop preload="auto"></audio>
                </section>
              </div>

              <section class="card controls" aria-labelledby="mv-settings">
                <h2 id="mv-settings" style="margin: 0; font-size: var(--type-lg); font-weight: 600">Output</h2>

                <div class="field">
                  <span class="ui-label" id="mv-shape-label">Shape</span>
                  <div class="seg" role="group" aria-labelledby="mv-shape-label">
                    @for (s of shapes; track s) {
                      <button type="button" class="opt" (click)="shape = s; refresh()" [attr.aria-pressed]="shape === s">{{ s === 'original' ? 'Original' : s }}</button>
                    }
                  </div>
                </div>
                <div class="field">
                  <span class="ui-label" id="mv-fit-label">When a clip is a different shape</span>
                  <div class="seg" role="group" aria-labelledby="mv-fit-label">
                    <button type="button" class="opt" (click)="fit = 'blur'; refresh()" [attr.aria-pressed]="fit === 'blur'">Blurred background</button>
                    <button type="button" class="opt" (click)="fit = 'bars'; refresh()" [attr.aria-pressed]="fit === 'bars'">Black bars</button>
                    <button type="button" class="opt" (click)="fit = 'crop'; refresh()" [attr.aria-pressed]="fit === 'crop'">Crop to fill</button>
                  </div>
                </div>
                <div class="field">
                  <span class="ui-label" id="mv-res-label">Resolution</span>
                  <div class="seg" role="group" aria-labelledby="mv-res-label">
                    <button type="button" class="opt" (click)="resolution = 720; refresh()" [attr.aria-pressed]="resolution === 720">720p</button>
                    <button type="button" class="opt" (click)="resolution = 1080; refresh()" [attr.aria-pressed]="resolution === 1080">1080p</button>
                  </div>
                  <span class="ui-hint">Output: {{ outWidth }}&times;{{ outHeight }}. Clips that already match and need no change are joined without re-encoding, at their own size.</span>
                </div>
                <label class="check"><input type="checkbox" [(ngModel)]="crossfade" (ngModelChange)="refresh()" data-testid="crossfade" /> Crossfade between clips (0.5&nbsp;s)</label>

                <div class="field">
                  <span class="ui-label">Music</span>
                  <button type="button" class="ui-btn ui-btn--secondary" (click)="musicInput.click()">
                    <svg lucideIcon="music-2" [size]="16" aria-hidden="true"></svg>
                    {{ music ? 'Change music' : 'Add a music track' }}
                  </button>
                  <input #musicInput type="file" accept="audio/*" (change)="onMusicSelected($event)" aria-label="Choose a music file" hidden />
                  @if (music) {
                    <div class="row"><span class="muted" style="flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap" data-testid="music-name">{{ music.name }}</span>
                      <button type="button" class="iconbtn" (click)="removeMusic()" aria-label="Remove the music track"><svg lucideIcon="x" [size]="18" aria-hidden="true"></svg></button></div>
                    <label class="ui-label" for="mv-music-vol">Music volume</label>
                    <div class="row"><input id="mv-music-vol" type="range" min="0" max="100" step="1" [(ngModel)]="musicVolume" (ngModelChange)="refresh()" /><span class="val">{{ musicVolume }}%</span></div>
                    <label class="check"><input type="checkbox" [(ngModel)]="keepClipSound" (ngModelChange)="refresh()" data-testid="keep-sound" /> Keep the clips' sound under the music</label>
                    <span class="ui-hint">The music repeats if it is shorter than the video, is cut if it is longer, and fades out over the last second.</span>
                  }
                </div>

                @if (limitError) {
                  <p class="err" role="alert" data-testid="limit-error">{{ limitError }}</p>
                }
                @if (exportError) {
                  <p class="err" role="alert" data-testid="export-error">{{ exportError }}</p>
                }

                <div class="export">
                  @if (exportState === 'loading' || exportState === 'rendering') {
                    <div class="track" role="progressbar" aria-label="Joining progress" aria-valuemin="0" aria-valuemax="100" [attr.aria-valuenow]="exportProgress"><div [style.width.%]="exportProgress"></div></div>
                    <p class="note" data-testid="progress-text">{{ progressText }}</p>
                    <button type="button" class="ui-btn ui-btn--secondary" (click)="cancelExport()" data-testid="cancel">Cancel</button>
                  } @else {
                    <button type="button" class="ui-btn ui-btn--primary" (click)="exportVideo()" [disabled]="!!limitError || !items.length" data-testid="export">
                      <svg lucideIcon="download" [size]="16" aria-hidden="true"></svg>
                      Join and download MP4
                    </button>
                  }
                  @if (exportState === 'done') {
                    <p class="note" data-testid="done-note">{{ doneNote }} <a [href]="downloadUrl" [attr.download]="downloadName" data-testid="download-link">Download again</a></p>
                  }
                  <button type="button" class="ui-btn ui-btn--quiet" (click)="startOver()" [disabled]="exportState === 'loading' || exportState === 'rendering'">Start over</button>
                </div>
              </section>
            </div>
          }
        </div>
      </main>
      <app-site-footer />
    </div>
  `,
})
export class MergeVideoComponent implements OnInit, OnDestroy {
  private readonly document = inject(DOCUMENT);
  private readonly engine = new MergeEngine();

  @ViewChild('previewCanvas') previewCanvas?: ElementRef<HTMLCanvasElement>;
  @ViewChild('pv') pv?: ElementRef<HTMLVideoElement>;
  @ViewChild('pa') pa?: ElementRef<HTMLAudioElement>;

  readonly shapes = SHAPES;
  readonly photoMin = PHOTO_MIN_SECONDS;
  readonly photoMax = PHOTO_MAX_SECONDS;

  items: MergeItem[] = [];
  music: { file: File; name: string; url: string } | null = null;
  shape: Shape = 'original';
  fit: Fit = 'blur';
  resolution: Resolution = 1080;
  crossfade = false;
  musicVolume = 60;
  keepClipSound = true;

  isDragOver = false;
  addError = '';
  dragIndex = -1;
  dropIndex = -1;

  exportState: ExportState = 'idle';
  exportError = '';
  exportProgress = 0;
  progressText = '';
  doneNote = '';
  downloadUrl = '';
  downloadName = 'merged.mp4';

  playing = false;
  previewTime = 0;

  private nextId = 1;
  private cancelled = false;
  private exportStartedAt = 0;
  private raf = 0;
  private playStartedAt = 0;
  private playStartTime = 0;
  private loadedClip = -1;

  ngOnInit(): void {
    setPageSeo(this.document, {
      title: 'Merge Videos and Photos into One Video Free | Indifferent',
      description: 'Join several videos and photos into one MP4, reorder them, add music and a crossfade. Free, private, processed in your browser. Nothing uploads anywhere.',
      canonical: 'https://indifferent.fun/tools/merge-video/',
    });
    setJsonLd(this.document, 'software-merge-video', {
      '@context': 'https://schema.org',
      '@type': 'SoftwareApplication',
      name: 'Indifferent Video Merger',
      url: 'https://indifferent.fun/tools/merge-video/',
      applicationCategory: 'MultimediaApplication',
      operatingSystem: 'Web',
      description: 'Join videos and photos into one MP4 in your browser. Nothing is uploaded.',
      offers: { '@type': 'Offer', price: '0', priceCurrency: 'USD', description: 'Free, no account' },
      featureList: [
        'Join videos and photos in any order',
        'Original, 9:16, 1:1, 16:9 and 4:5 shapes',
        'Crossfade and a music track',
        'Runs entirely in the browser',
      ],
    });
  }

  ngOnDestroy(): void {
    cancelAnimationFrame(this.raf);
    this.engine.cancel();
    for (const it of this.items) URL.revokeObjectURL(it.url);
    if (this.music) URL.revokeObjectURL(this.music.url);
    if (this.downloadUrl) URL.revokeObjectURL(this.downloadUrl);
  }

  // ---------------------------------------------------------------- derived

  private get durations(): number[] {
    return this.items.map((i) => i.duration);
  }
  get xf(): number {
    return this.crossfade ? effectiveCrossfade(this.durations, CROSSFADE_SECONDS) : 0;
  }
  get totalSeconds(): number {
    return outputSeconds(this.durations, this.xf);
  }
  get previewLength(): number {
    return this.durations.reduce((a, b) => a + b, 0);
  }
  get totalBytes(): number {
    return this.items.reduce((a, i) => a + i.file.size, 0) + (this.music?.file.size ?? 0);
  }
  get limitError(): string {
    return limitMessage({ count: this.items.length, totalBytes: this.totalBytes, seconds: this.totalSeconds });
  }
  private get out(): { width: number; height: number } {
    return outputSize(this.shape, this.resolution, this.items[0] ?? null);
  }
  get outWidth(): number { return this.out.width; }
  get outHeight(): number { return this.out.height; }

  clock(s: number): string {
    return formatClock(s);
  }

  // ------------------------------------------------------------- adding files

  onDragOver(e: DragEvent): void {
    e.preventDefault();
    this.isDragOver = true;
  }

  onDrop(e: DragEvent): void {
    e.preventDefault();
    this.isDragOver = false;
    const files = e.dataTransfer?.files;
    if (files?.length) void this.addFiles(Array.from(files));
  }

  onFilesSelected(e: Event): void {
    const input = e.target as HTMLInputElement;
    const files = Array.from(input.files ?? []);
    input.value = '';
    if (files.length) void this.addFiles(files);
  }

  async addFiles(files: File[]): Promise<void> {
    this.addError = '';
    const problems: string[] = [];
    let bytes = this.totalBytes;
    for (const file of files) {
      const isVideo = VIDEO_TYPES.includes(file.type);
      const isImage = IMAGE_TYPES.includes(file.type);
      if (!isVideo && !isImage) {
        problems.push(`${file.name} is not a supported file. Use MP4, MOV or WebM video, or JPG, PNG or WebP photos.`);
        continue;
      }
      if (this.items.length >= MAX_FILES) {
        problems.push(limitMessage({ count: MAX_FILES + 1, totalBytes: 0, seconds: 0 }));
        break;
      }
      if (bytes + file.size > MAX_TOTAL_BYTES) {
        problems.push(`${file.name} was not added because the files would pass 500 MB in total.`);
        continue;
      }
      try {
        const item = isVideo ? await this.readVideo(file) : await this.readImage(file);
        this.items = [...this.items, item];
        bytes += file.size;
      } catch {
        problems.push(`${file.name} could not be read. It may be damaged, or this browser may not support its format.`);
      }
    }
    this.addError = [...new Set(problems)].join(' ');
    this.afterChange();
  }

  private readVideo(file: File): Promise<MergeItem> {
    const url = URL.createObjectURL(file);
    return new Promise((resolve, reject) => {
      const v = document.createElement('video');
      v.muted = true;
      v.preload = 'auto';
      v.playsInline = true;
      const fail = (): void => {
        URL.revokeObjectURL(url);
        reject(new Error('unreadable'));
      };
      const timer = window.setTimeout(fail, 15000);
      v.onerror = (): void => {
        window.clearTimeout(timer);
        fail();
      };
      v.onloadedmetadata = (): void => {
        if (!isFinite(v.duration) || v.duration <= 0 || !v.videoWidth) {
          window.clearTimeout(timer);
          fail();
          return;
        }
        v.currentTime = Math.min(0.1, v.duration / 2);
      };
      v.onseeked = (): void => {
        window.clearTimeout(timer);
        let thumb = '';
        try {
          const c = document.createElement('canvas');
          c.width = 128;
          c.height = Math.max(1, Math.round((128 * v.videoHeight) / v.videoWidth));
          c.getContext('2d')?.drawImage(v, 0, 0, c.width, c.height);
          thumb = c.toDataURL('image/jpeg', 0.6);
        } catch {
          // A missing thumbnail only costs the picture in the list.
        }
        resolve({ id: this.nextId++, kind: 'video', file, name: file.name, url, duration: v.duration, width: v.videoWidth, height: v.videoHeight, thumb });
      };
      v.src = url;
    });
  }

  private readImage(file: File): Promise<MergeItem> {
    const url = URL.createObjectURL(file);
    return new Promise((resolve, reject) => {
      const img = new Image();
      img.onload = (): void => {
        resolve({ id: this.nextId++, kind: 'image', file, name: file.name, url, duration: PHOTO_DEFAULT_SECONDS, width: img.naturalWidth, height: img.naturalHeight, thumb: url, image: img });
      };
      img.onerror = (): void => {
        URL.revokeObjectURL(url);
        reject(new Error('unreadable'));
      };
      img.src = url;
    });
  }

  onMusicSelected(e: Event): void {
    const input = e.target as HTMLInputElement;
    const file = input.files?.[0];
    input.value = '';
    if (!file) return;
    if (!file.type.startsWith('audio/')) {
      this.addError = `${file.name} is not an audio file.`;
      return;
    }
    if (this.totalBytes - (this.music?.file.size ?? 0) + file.size > MAX_TOTAL_BYTES) {
      this.addError = 'The music track would take the files past 500 MB in total.';
      return;
    }
    this.addError = '';
    if (this.music) URL.revokeObjectURL(this.music.url);
    this.music = { file, name: file.name, url: URL.createObjectURL(file) };
    this.afterChange();
  }

  removeMusic(): void {
    if (this.music) URL.revokeObjectURL(this.music.url);
    this.music = null;
    this.afterChange();
  }

  // --------------------------------------------------------------- the list

  move(from: number, to: number): void {
    this.items = moveItem(this.items, from, to);
    this.afterChange();
  }

  remove(index: number): void {
    const [gone] = this.items.splice(index, 1);
    if (gone) URL.revokeObjectURL(gone.url);
    this.items = [...this.items];
    this.addError = '';
    this.afterChange();
  }

  setPhotoSeconds(item: MergeItem, value: unknown): void {
    const n = Number(value);
    if (!isFinite(n)) return;
    item.duration = Math.min(PHOTO_MAX_SECONDS, Math.max(PHOTO_MIN_SECONDS, Math.round(n)));
    this.afterChange();
  }

  onItemDragStart(e: DragEvent, index: number): void {
    this.dragIndex = index;
    e.dataTransfer?.setData('text/plain', String(index));
    if (e.dataTransfer) e.dataTransfer.effectAllowed = 'move';
  }

  onItemDragOver(e: DragEvent, index: number): void {
    if (this.dragIndex < 0) return;
    e.preventDefault();
    this.dropIndex = index;
  }

  onItemDrop(e: DragEvent, index: number): void {
    if (this.dragIndex < 0) return;
    e.preventDefault();
    e.stopPropagation();
    this.move(this.dragIndex, index);
    this.onItemDragEnd();
  }

  onItemDragEnd(): void {
    this.dragIndex = -1;
    this.dropIndex = -1;
  }

  startOver(): void {
    this.pause();
    for (const it of this.items) URL.revokeObjectURL(it.url);
    this.items = [];
    this.removeMusic();
    if (this.downloadUrl) URL.revokeObjectURL(this.downloadUrl);
    this.downloadUrl = '';
    this.exportState = 'idle';
    this.exportError = '';
    this.addError = '';
    this.previewTime = 0;
  }

  private afterChange(): void {
    this.exportState = this.exportState === 'done' || this.exportState === 'error' ? 'idle' : this.exportState;
    this.exportError = '';
    this.loadedClip = -1;
    this.previewTime = Math.min(this.previewTime, this.previewLength);
    this.refresh();
  }

  /** Redraws the preview after a setting changed. */
  refresh(): void {
    setTimeout(() => this.drawPreview());
  }

  // ---------------------------------------------------------------- preview

  private clipAt(time: number): { index: number; offset: number } {
    let start = 0;
    for (let i = 0; i < this.items.length; i++) {
      const end = start + this.items[i].duration;
      if (time < end || i === this.items.length - 1) return { index: i, offset: Math.min(Math.max(0, time - start), this.items[i].duration) };
      start = end;
    }
    return { index: -1, offset: 0 };
  }

  togglePlay(): void {
    if (this.playing) this.pause();
    else this.play();
  }

  private play(): void {
    if (!this.items.length) return;
    if (this.previewTime >= this.previewLength - 0.05) this.previewTime = 0;
    this.playing = true;
    this.playStartedAt = performance.now();
    this.playStartTime = this.previewTime;
    this.loadedClip = -1;
    const pa = this.pa?.nativeElement;
    if (pa && this.music) {
      pa.src = this.music.url;
      pa.volume = this.musicVolume / 100;
      pa.currentTime = this.previewTime;
      void pa.play().catch(() => undefined);
    }
    const tick = (): void => {
      if (!this.playing) return;
      this.previewTime = this.playStartTime + (performance.now() - this.playStartedAt) / 1000;
      if (this.previewTime >= this.previewLength) {
        this.previewTime = this.previewLength;
        this.pause();
        return;
      }
      this.drawPreview();
      this.raf = requestAnimationFrame(tick);
    };
    this.raf = requestAnimationFrame(tick);
  }

  private pause(): void {
    this.playing = false;
    cancelAnimationFrame(this.raf);
    this.pv?.nativeElement.pause();
    this.pa?.nativeElement.pause();
  }

  scrubTo(value: unknown): void {
    const t = Number(value);
    if (!isFinite(t)) return;
    this.previewTime = Math.min(Math.max(0, t), this.previewLength);
    this.playStartedAt = performance.now();
    this.playStartTime = this.previewTime;
    this.loadedClip = -1;
    if (this.pa?.nativeElement && this.music) this.pa.nativeElement.currentTime = this.previewTime;
    this.drawPreview();
  }

  drawPreview(): void {
    const canvas = this.previewCanvas?.nativeElement;
    const ctx = canvas?.getContext('2d');
    if (!canvas || !ctx || !this.items.length) return;
    const { width, height } = this.out;
    const scale = Math.min(1, 640 / Math.max(width, height));
    const W = Math.max(2, Math.round(width * scale));
    const H = Math.max(2, Math.round(height * scale));
    if (canvas.width !== W) canvas.width = W;
    if (canvas.height !== H) canvas.height = H;
    ctx.fillStyle = '#000';
    ctx.fillRect(0, 0, W, H);
    const { index, offset } = this.clipAt(this.previewTime);
    const item = this.items[index];
    if (!item) return;
    let source: CanvasImageSource | null = null;
    if (item.kind === 'image') {
      source = item.image ?? null;
    } else {
      const video = this.pv?.nativeElement;
      if (video) {
        if (this.loadedClip !== index) {
          this.loadedClip = index;
          video.src = item.url;
          video.currentTime = offset;
          video.muted = !!this.music && !this.keepClipSound;
          video.volume = this.music ? 0.5 : 1;
        }
        if (this.playing && video.paused) void video.play().catch(() => undefined);
        if (!this.playing && !video.paused) video.pause();
        if (video.readyState >= 2) source = video;
      }
    }
    if (!source) return;
    const sw = item.width;
    const sh = item.height;
    if (this.fit === 'blur') {
      const cover = Math.max(W / sw, H / sh);
      ctx.save();
      ctx.filter = 'blur(16px)';
      ctx.drawImage(source, (W - sw * cover) / 2, (H - sh * cover) / 2, sw * cover, sh * cover);
      ctx.restore();
    }
    const k = this.fit === 'crop' ? Math.max(W / sw, H / sh) : Math.min(W / sw, H / sh);
    ctx.drawImage(source, (W - sw * k) / 2, (H - sh * k) / 2, sw * k, sh * k);
  }

  // ----------------------------------------------------------------- export

  cancelExport(): void {
    this.cancelled = true;
    this.engine.cancel();
  }

  private async rasterPhoto(item: MergeItem): Promise<Uint8Array> {
    // Drawing through a canvas applies the photo's rotation tag and turns every format into PNG, which FFmpeg always reads.
    const k = Math.min(1, PHOTO_MAX_SIDE / Math.max(item.width, item.height));
    const c = document.createElement('canvas');
    c.width = Math.max(2, Math.round(item.width * k));
    c.height = Math.max(2, Math.round(item.height * k));
    const ctx = c.getContext('2d');
    if (!ctx || !item.image) throw new Error('photo could not be prepared');
    ctx.fillStyle = '#000';
    ctx.fillRect(0, 0, c.width, c.height);
    ctx.drawImage(item.image, 0, 0, c.width, c.height);
    const blob: Blob = await new Promise((resolve, reject) => c.toBlob((b) => (b ? resolve(b) : reject(new Error('photo could not be prepared'))), 'image/png'));
    return new Uint8Array(await blob.arrayBuffer());
  }

  async exportVideo(): Promise<void> {
    if (!this.items.length || this.limitError || this.exportState === 'loading' || this.exportState === 'rendering') return;
    this.pause();
    this.cancelled = false;
    this.exportError = '';
    this.exportProgress = 0;
    this.exportState = 'loading';
    this.exportStartedAt = Date.now();
    this.progressText = 'Loading the video engine. This takes a moment the first time.';
    const items = this.items.slice();
    const music = this.music;
    try {
      await this.engine.ensure();
      this.throwIfCancelled();
      this.progressText = 'Checking the clips.';
      const files: EngineFile[] = [];
      const inputs: string[] = [];
      for (let i = 0; i < items.length; i++) {
        const it = items[i];
        const name = it.kind === 'image' ? `in${i}.png` : `in${i}.${fileExtension(it.name, it.file.type)}`;
        inputs.push(name);
        files.push({ name, data: it.kind === 'image' ? await this.rasterPhoto(it) : it.file });
      }
      this.throwIfCancelled();

      // Read every video's streams in one command, to learn which have sound and whether they match closely enough to copy.
      const videoIdx = items.map((it, i) => (it.kind === 'video' ? i : -1)).filter((i) => i >= 0);
      const probes: Probe[] = items.map(() => ({ video: null, audio: null, rotated: false }));
      if (videoIdx.length) {
        const probeArgs = ['-hide_banner', ...videoIdx.flatMap((i) => ['-i', inputs[i]])];
        const probed = await this.engine.run(videoIdx.map((i) => files[i]), probeArgs);
        parseProbes(probed.log, videoIdx.length).forEach((p, k) => (probes[videoIdx[k]] = p));
      }
      this.throwIfCancelled();

      this.exportState = 'rendering';
      this.exportStartedAt = Date.now();
      this.progressText = 'Joining.';
      let result;
      let doneNote: string;
      if (canFastJoin(probes, items.map((i) => i.kind), { shape: this.shape, crossfade: this.xf, music: !!music })) {
        const fast = buildFastJoin(inputs);
        files.push({ name: 'list.txt', data: new TextEncoder().encode(fast.list) });
        result = await this.engine.run(files, fast.args, 'out.mp4');
        doneNote = 'Joined without re-encoding, so there is no quality loss.';
      } else {
        let musicName = '';
        if (music) {
          musicName = `music.${fileExtension(music.name, music.file.type)}`;
          files.push({ name: musicName, data: music.file });
        }
        const plan: PlanClip[] = items.map((it, i) => ({
          kind: it.kind,
          inputName: inputs[i],
          duration: it.duration,
          width: it.width,
          height: it.height,
          hasAudio: !!probes[i].audio,
        }));
        const convert = buildConvert(plan, {
          shape: this.shape,
          fit: this.fit,
          resolution: this.resolution,
          crossfade: this.crossfade ? CROSSFADE_SECONDS : 0,
          music: music ? { inputName: musicName, volume: this.musicVolume / 100, keepClipSound: this.keepClipSound } : null,
        });
        result = await this.engine.run(files, convert.args, 'out.mp4', (line) => this.onEngineLine(line, convert.seconds));
        doneNote = `Converted and joined at ${convert.width}\u00d7${convert.height}.`;
      }
      this.throwIfCancelled();
      if (result.status !== 0 || !result.output?.byteLength) {
        throw new Error(lastError(result.log) || `the video engine stopped with code ${result.status}`);
      }
      const data = result.output;
      const buf = data.buffer.slice(data.byteOffset, data.byteOffset + data.byteLength) as ArrayBuffer;
      if (this.downloadUrl) URL.revokeObjectURL(this.downloadUrl);
      this.downloadUrl = URL.createObjectURL(new Blob([buf], { type: 'video/mp4' }));
      this.downloadName = 'merged-video.mp4';
      this.doneNote = doneNote;
      const link = document.createElement('a');
      link.href = this.downloadUrl;
      link.download = this.downloadName;
      document.body.appendChild(link);
      link.click();
      document.body.removeChild(link);
      this.exportProgress = 100;
      this.exportState = 'done';
    } catch (err) {
      if (this.cancelled || err instanceof CancelledError) {
        this.exportState = 'idle';
        this.exportError = '';
      } else {
        const detail = err instanceof Error ? err.message : String(err);
        this.exportState = 'error';
        this.exportError = `Joining failed${detail ? ` (${detail.slice(0, 140)})` : ''}. Try fewer or smaller files, or a lower resolution.`;
      }
    }
  }

  private throwIfCancelled(): void {
    if (this.cancelled) throw new CancelledError();
  }

  private onEngineLine(line: string, total: number): void {
    const t = parseProgressSeconds(line);
    if (t === null || total <= 0) return;
    const ratio = Math.min(0.99, t / total);
    this.exportProgress = Math.round(ratio * 100);
    const elapsed = (Date.now() - this.exportStartedAt) / 1000;
    this.progressText =
      ratio > 0.03 && elapsed > 3
        ? `Joining, ${this.exportProgress}%. About ${formatClock((elapsed / ratio) * (1 - ratio))} left.`
        : `Joining, ${this.exportProgress}%.`;
  }
}
