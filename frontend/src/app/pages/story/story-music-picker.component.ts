import { HttpEventType } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, OnDestroy, OnInit, computed, inject, input, output, signal } from '@angular/core';
import { LucideDynamicIcon } from '@lucide/angular';
import { Subscription } from 'rxjs';
import { switchMap } from 'rxjs/operators';
import {
  MUSIC_ACCEPT,
  MUSIC_MIN_SECONDS,
  MusicMode,
  MusicState,
  checkMusicFile,
  describeMusicUploadProblem,
  formatBytes,
  formatTrackLength,
  musicExtension,
} from './story-music';
import { MusicLimits, MusicTrack } from './story-video.models';
import { StoryVideoService } from './story-video.service';

/** How long to wait for the browser to read a file's length before uploading without it. */
const READ_TIMEOUT_MS = 5000;

/**
 * Background music for a story video (#334): none (the default), a file of the
 * person's own, or a track from the music library. The file goes straight from
 * the browser to private storage with a link the API signs for its type and
 * size; its name never leaves the browser.
 *
 * The panel keeps the state (`value`), so a chosen file is still chosen when the
 * form is drawn again. The volume is what the music is mixed at before it dips
 * under the narration, so it is offered only once there is music.
 */
@Component({
  selector: 'app-story-music-picker',
  standalone: true,
  imports: [LucideDynamicIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [`
    :host { display: block; }
    fieldset { margin: 0; padding: 0; border: 0; min-width: 0; }
    legend { padding: 0; font-weight: 600; }
    .hint { margin: var(--space-3xs) 0 0; font-size: var(--type-sm); color: var(--color-ink-2); max-width: 42rem; }
    .opts { margin-top: var(--space-xs); display: grid; gap: var(--space-xs); }
    @media (min-width: 48rem) { .opts { grid-template-columns: repeat(3, minmax(0, 1fr)); } }
    .opt { position: relative; display: flex; align-items: flex-start; gap: var(--space-sm); min-height: 44px; padding: var(--space-xs) var(--space-sm); border: 1px solid var(--color-muted); border-radius: var(--radius-control); cursor: pointer; }
    .opt:hover { border-color: var(--color-ink-2); }
    .opt:has(input:checked) { border-color: var(--color-accent); box-shadow: inset 0 0 0 1px var(--color-accent); }
    .opt:has(input:focus-visible) { outline: 2px solid var(--color-focus); outline-offset: 2px; }
    .opt:has(input:disabled) { cursor: not-allowed; opacity: 0.6; }
    .opt input { margin: 3px 0 0; width: 1.125rem; height: 1.125rem; flex: none; accent-color: var(--color-accent); }
    .opt input:focus-visible { outline: none; }
    .name { display: block; font-weight: 600; }
    .blurb { display: block; font-size: var(--type-sm); color: var(--color-ink-2); overflow-wrap: anywhere; }
    .box { margin-top: var(--space-sm); display: flex; flex-direction: column; align-items: flex-start; gap: var(--space-sm); }
    .box > * { max-width: 100%; }
    .pick { position: relative; }
    .pick input { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); clip-path: inset(50%); white-space: nowrap; }
    .pick:focus-within { outline: 2px solid var(--color-focus); outline-offset: 2px; border-radius: var(--radius-control); }
    .pick.off { opacity: 0.6; cursor: not-allowed; }
    .file { margin: 0; font-weight: 600; overflow-wrap: anywhere; }
    .meta { margin: 0; font-size: var(--type-sm); color: var(--color-ink-2); }
    .bar { width: min(100%, 24rem); height: 0.5rem; accent-color: var(--color-accent); }
    .row { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-xs); }
    .err { margin: 0; display: flex; gap: var(--space-xs); align-items: flex-start; }
    .err svg { flex: none; margin-top: 2px; color: var(--color-negative); }
    audio { width: min(100%, 24rem); }
    .tracks { margin: 0; padding: 0; border: 0; min-width: 0; width: 100%; display: flex; flex-direction: column; gap: var(--space-xs); }
    .src { display: inline-flex; align-items: center; gap: var(--space-3xs); min-height: 44px; color: var(--color-accent-text); font-size: var(--type-sm); }
    .warn { margin: var(--space-3xs) 0 0; padding: var(--space-3xs) var(--space-xs); display: inline-block; font-size: var(--type-xs); font-weight: 700; letter-spacing: 0.02em; border: 1px solid color-mix(in oklab, var(--color-caution) 55%, transparent); border-radius: var(--radius-control); color: var(--color-ink); }
    .vol { width: min(100%, 24rem); }
  `],
  template: `
    <fieldset [disabled]="disabled()" aria-describedby="music-hint" data-testid="music-picker">
      <legend>Background music</legend>
      <p class="hint" id="music-hint">
        Plays quietly under the narration and dips while someone speaks. It loops if it is shorter than the video, and fades
        out at the end.
      </p>
      <div class="opts">
        <label class="opt">
          <input type="radio" name="music-mode" value="off" [checked]="value().mode === 'off'" (change)="setMode('off')" data-testid="music-off" />
          <span><span class="name">No music</span><span class="blurb">Only the narration</span></span>
        </label>
        @if (limits().upload) {
          <label class="opt">
            <input type="radio" name="music-mode" value="upload" [checked]="value().mode === 'upload'" (change)="setMode('upload')" data-testid="music-upload" />
            <span><span class="name">Your own music</span><span class="blurb">MP3, M4A or WAV, up to {{ maxSize() }}</span></span>
          </label>
        }
        @if (limits().library) {
          <label class="opt">
            <input type="radio" name="music-mode" value="library" [checked]="value().mode === 'library'" (change)="setMode('library')" data-testid="music-library" />
            <span><span class="name">Music library</span><span class="blurb">Tracks chosen for story videos</span></span>
          </label>
        }
      </div>

      @if (value().mode === 'upload') {
        <div class="box" data-testid="music-upload-box">
          @if (value().busy) {
            <p class="meta" aria-live="polite" data-testid="music-progress">Uploading {{ uploadName() }}: {{ percent() }}%</p>
            <progress class="bar" max="100" [value]="percent()" aria-label="Music upload"></progress>
            <button type="button" class="ui-btn ui-btn--quiet" (click)="cancelUpload()" data-testid="music-cancel">Stop the upload</button>
          } @else if (value().upload; as u) {
            <p class="file" data-testid="music-file">{{ u.name }}</p>
            <p class="meta">{{ u.seconds ? length(u.seconds) + ' · ' : '' }}{{ size(u.size) }}</p>
            @if (previewUrl()) {
              <audio [src]="previewUrl()" controls preload="metadata" aria-label="Listen to your music"></audio>
            }
          }
          @if (!value().busy) {
            <label class="pick ui-btn ui-btn--secondary" [class.off]="disabled()">
              <svg lucideIcon="upload" [size]="16" aria-hidden="true"></svg>
              {{ value().upload ? 'Choose another file' : 'Choose a music file' }}
              <input type="file" [accept]="accept" [disabled]="disabled()" (change)="onFile($event)" data-testid="music-file-input" />
            </label>
          }
          @if (uploadError()) {
            <p class="err" role="alert" data-testid="music-error">
              <svg lucideIcon="triangle-alert" [size]="16" aria-hidden="true"></svg>
              <span>{{ uploadError() }}</span>
            </p>
          }
          <p class="hint" data-testid="music-rights">
            Only use music you have the right to use. A site such as YouTube may claim or mute a video with music that is not
            yours. A file you upload but do not use is deleted after 7 days. You can upload {{ limits().dailyUploads }} files a
            day.
          </p>
        </div>
      }

      @if (value().mode === 'library') {
        <div class="box" data-testid="music-library-box">
          @if (libraryLoading()) {
            <p class="meta" aria-live="polite">
              <svg lucideIcon="loader-2" [size]="16" aria-hidden="true" class="ui-spin"></svg>
              Loading the music library…
            </p>
          } @else if (libraryError()) {
            <p class="err" role="alert" data-testid="music-library-error">
              <svg lucideIcon="triangle-alert" [size]="16" aria-hidden="true"></svg>
              <span>The music library could not be loaded.</span>
            </p>
            <button type="button" class="ui-btn ui-btn--secondary" (click)="loadLibrary()">Try again</button>
          } @else if (tracks().length === 0) {
            <p class="meta" data-testid="music-library-empty">There are no tracks in the library yet. You can use your own music instead.</p>
          } @else {
            <fieldset class="tracks">
              <legend class="sr-only">Choose a track</legend>
              @for (t of tracks(); track t.id) {
                <label class="opt" [attr.data-track]="t.id">
                  <input type="radio" name="music-track" [value]="t.id" [checked]="value().trackId === t.id" (change)="pickTrack(t)" />
                  <span>
                    <span class="name">{{ t.title }}</span>
                    <span class="blurb">{{ trackLine(t) }}</span>
                    <span class="blurb">{{ t.license }}. {{ t.attribution }}</span>
                    @if (t.warning) {
                      <span class="warn" data-testid="music-warning">{{ t.warning }}</span>
                    }
                  </span>
                </label>
              }
            </fieldset>
            @if (chosenTrack(); as t) {
              <a class="src" [href]="t.sourceUrl" target="_blank" rel="noopener noreferrer" data-testid="music-source">
                Where “{{ t.title }}” comes from
                <svg lucideIcon="arrow-up-right" [size]="14" aria-hidden="true"></svg>
                <span class="sr-only">(opens in a new tab)</span>
              </a>
            }
          }
        </div>
      }

      @if (hasMusic()) {
        <div class="ui-f vol box">
          <label class="ui-flabel" for="music-volume">
            <span>Music volume</span>
            <span class="ui-val" data-testid="music-volume-value">{{ volumePercent() }}%</span>
          </label>
          <input
            id="music-volume"
            type="range"
            class="ui-range"
            min="5"
            max="100"
            step="5"
            [value]="volumePercent()"
            [attr.aria-valuetext]="volumePercent() + ' percent'"
            (input)="setVolume($event)"
            data-testid="music-volume"
          />
        </div>
      }
    </fieldset>
  `,
})
export class StoryMusicPickerComponent implements OnInit, OnDestroy {
  private readonly service = inject(StoryVideoService);

  readonly limits = input.required<MusicLimits>();
  readonly value = input.required<MusicState>();
  readonly disabled = input(false);
  readonly valueChange = output<MusicState>();

  protected readonly accept = MUSIC_ACCEPT;
  protected readonly percent = signal(0);
  protected readonly uploadName = signal('');
  protected readonly uploadError = signal('');
  protected readonly tracks = signal<MusicTrack[]>([]);
  protected readonly libraryLoading = signal(false);
  protected readonly libraryError = signal(false);
  private libraryLoaded = false;
  private uploadSub?: Subscription;
  private readonly objectUrl = signal('');

  protected readonly maxSize = computed(() => formatBytes(this.limits().maxUploadBytes));
  protected readonly volumePercent = computed(() => Math.round(this.value().volume * 100));
  protected readonly chosenTrack = computed(() => this.tracks().find((t) => t.id === this.value().trackId) ?? null);
  protected readonly hasMusic = computed(() => {
    const v = this.value();
    return (v.mode === 'upload' && !!v.upload && !v.busy) || (v.mode === 'library' && !!v.trackId);
  });
  protected readonly previewUrl = computed(() => (this.value().upload?.file ? this.objectUrl() : ''));

  ngOnInit(): void {
    const v = this.value();
    // A picker drawn again after an upload was cut short starts that upload over.
    if (v.busy) this.emit({ ...v, busy: false, upload: undefined });
    if (v.upload?.file) this.objectUrl.set(URL.createObjectURL(v.upload.file));
    if (v.mode === 'library') this.loadLibrary();
  }

  ngOnDestroy(): void {
    this.uploadSub?.unsubscribe();
    this.revokePreview();
  }

  protected setMode(mode: MusicMode): void {
    this.uploadError.set('');
    this.emit({ ...this.value(), mode });
    if (mode === 'library') this.loadLibrary();
  }

  protected setVolume(event: Event): void {
    const pct = Number((event.target as HTMLInputElement).value);
    if (Number.isFinite(pct)) this.emit({ ...this.value(), volume: Math.min(100, Math.max(5, pct)) / 100 });
  }

  protected pickTrack(t: MusicTrack): void {
    this.emit({ ...this.value(), trackId: t.id, trackTitle: t.title });
  }

  loadLibrary(): void {
    if (this.libraryLoaded || this.libraryLoading()) return;
    this.libraryLoading.set(true);
    this.libraryError.set(false);
    this.service.musicLibrary().subscribe({
      next: (lib) => {
        this.libraryLoaded = true;
        this.libraryLoading.set(false);
        this.tracks.set(lib?.tracks ?? []);
        const v = this.value();
        if (v.trackId && !this.tracks().some((t) => t.id === v.trackId)) {
          this.emit({ ...v, trackId: undefined, trackTitle: undefined });
        }
      },
      error: () => {
        this.libraryLoading.set(false);
        this.libraryError.set(true);
      },
    });
  }

  protected trackLine(t: MusicTrack): string {
    return [t.artist, t.mood, formatTrackLength(t.seconds)].filter(Boolean).join(' · ');
  }

  protected length(seconds: number): string {
    return formatTrackLength(seconds);
  }

  protected size(bytes: number): string {
    return formatBytes(bytes);
  }

  protected async onFile(event: Event): Promise<void> {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0];
    input.value = '';
    if (!file) return;
    this.uploadError.set('');
    const problem = checkMusicFile(file, this.limits());
    if (problem) {
      this.uploadError.set(problem);
      return;
    }
    const seconds = await readSeconds(file);
    if (seconds !== undefined && seconds < MUSIC_MIN_SECONDS) {
      this.uploadError.set('That music is shorter than 1 second. Choose a longer file.');
      return;
    }
    this.upload(file, seconds);
  }

  private upload(file: File, seconds: number | undefined): void {
    const ext = musicExtension(file.name);
    this.uploadSub?.unsubscribe();
    this.percent.set(0);
    this.uploadName.set(file.name);
    const before = this.value();
    this.emit({ ...before, busy: true });
    let key = '';
    this.uploadSub = this.service
      // The name stays here: the API is told only the extension, to tell the formats apart.
      .musicUploadLink({ contentType: file.type, size: file.size, fileName: `music.${ext}` })
      .pipe(
        switchMap((link) => {
          key = link.uploadKey;
          return this.service.putMusic(link, file);
        }),
      )
      .subscribe({
        next: (e) => {
          if (e.type === HttpEventType.UploadProgress && e.total) {
            this.percent.set(Math.min(99, Math.floor((e.loaded / e.total) * 100)));
          } else if (e.type === HttpEventType.Response) {
            this.percent.set(100);
            this.revokePreview();
            this.objectUrl.set(URL.createObjectURL(file));
            this.emit({ ...this.value(), busy: false, upload: { key, name: file.name, size: file.size, seconds, file } });
          }
        },
        error: (err) => {
          this.uploadError.set(describeMusicUploadProblem(err, this.limits().dailyUploads));
          this.emit({ ...this.value(), busy: false, upload: before.upload });
        },
      });
  }

  protected cancelUpload(): void {
    this.uploadSub?.unsubscribe();
    this.uploadSub = undefined;
    this.uploadError.set('The upload was stopped. Choose the file again to upload it.');
    this.emit({ ...this.value(), busy: false });
  }

  private revokePreview(): void {
    const url = this.objectUrl();
    if (url) URL.revokeObjectURL(url);
    this.objectUrl.set('');
  }

  private emit(state: MusicState): void {
    this.valueChange.emit(state);
  }
}

/** The file's length as the browser reads it, or undefined when it cannot tell in time. */
function readSeconds(file: Blob): Promise<number | undefined> {
  return new Promise((resolve) => {
    const url = URL.createObjectURL(file);
    const audio = new Audio();
    let done = false;
    const finish = (s: number | undefined) => {
      if (done) return;
      done = true;
      clearTimeout(timer);
      audio.removeAttribute('src');
      URL.revokeObjectURL(url);
      resolve(s);
    };
    const timer = setTimeout(() => finish(undefined), READ_TIMEOUT_MS);
    audio.preload = 'metadata';
    audio.onloadedmetadata = () => finish(Number.isFinite(audio.duration) ? audio.duration : undefined);
    audio.onerror = () => finish(undefined);
    audio.src = url;
  });
}
