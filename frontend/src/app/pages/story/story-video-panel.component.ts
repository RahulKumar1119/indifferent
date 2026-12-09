import { DOCUMENT, DatePipe, NgTemplateOutlet } from '@angular/common';
import { HttpErrorResponse } from '@angular/common/http';
import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  OnDestroy,
  afterNextRender,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import { LucideDynamicIcon } from '@lucide/angular';
import { Subscription, timer } from 'rxjs';
import { switchMap } from 'rxjs/operators';
import { StoryPlanProblem } from './story-plan-problem';
import { StoryProblemComponent } from './story-problem.component';
import { StoryFormat } from './story-plan.models';
import { StoryVideoOptionsComponent, VideoOptions } from './story-video-options.component';
import { StoryMusicPickerComponent } from './story-music-picker.component';
import { MusicState, musicBlocker, musicChoiceOf, musicOff } from './story-music';
import { CaptionPreference } from '../../shared/caption-preference.service';
import { captionPayload, withSavedStyle } from '../../shared/caption-style';
import { StoryVideoProgressComponent } from './story-video-progress.component';
import { VideoContext, describeVideoProblem } from './story-video-problem';
import {
  MUSIC_ERROR_CODES,
  PICTURE_ERROR_CODES,
  StoryVideo,
  StoryVideoLimits,
  captionLabel,
  formatLength,
  isActive,
  sceneInMessage,
  wasCancelled,
} from './story-video.models';
import { StoryVideoService } from './story-video.service';
import { PostCopyComponent } from '../../shared/post-copy/post-copy.component';
import { PostCopyTarget } from '../../shared/post-copy/post-copy.models';
import { PostCopyService } from '../../shared/post-copy/post-copy.service';

/** Voices to offer if the limits cannot be loaded. The API refuses any it does not know. */
const FALLBACK_VOICES: Record<string, string[]> = {
  en: ['Joanna', 'Matthew', 'Amy', 'Brian', 'Aditi'],
  hi: ['Aditi'],
};

/** Polling gives up after this many failures in a row and asks the person to retry. */
const MAX_POLL_FAILURES = 5;
const MAX_POLL_DELAY_MS = 30_000;

/** Button looks from ui.css: one primary action per state, the rest secondary or quiet. */
const PRIMARY = 'ui-btn ui-btn--primary';
const SECONDARY = 'ui-btn ui-btn--secondary';
const QUIET = 'ui-btn ui-btn--quiet';
const DANGER = 'ui-btn ui-btn--danger';

/**
 * Turning a saved plan into a video, and everything that follows: choosing the
 * voice and the captions, following the work as it happens, cancelling it,
 * watching and downloading the result, and removing videos.
 *
 * The page can be closed and reopened at any point: on load it asks the API for
 * the videos made from this plan, and picks up one that is still being made.
 * That is also why two tabs cannot start two videos from one plan: the second is
 * told, and follows the first.
 */
@Component({
  selector: 'app-story-video-panel',
  standalone: true,
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [DatePipe, NgTemplateOutlet, LucideDynamicIcon, PostCopyComponent, StoryProblemComponent, StoryMusicPickerComponent, StoryVideoOptionsComponent, StoryVideoProgressComponent],
  styles: [`
    :host { display: block; }
    .video { scroll-margin-top: calc(56px + var(--space-md)); display: flex; flex-direction: column; gap: var(--space-md); padding-top: var(--space-lg); border-top: 1px solid var(--color-rule); font-family: var(--font-body); color: var(--color-ink); }
    .vh { margin: 0; font-size: var(--type-2xl); font-weight: 600; line-height: 1.15; letter-spacing: -0.01em; }
    .vh:focus, h3:focus { outline: none; }
    h3 { margin: 0; font-size: var(--type-lg); font-weight: 600; line-height: 1.25; }
    .card { display: flex; flex-direction: column; align-items: flex-start; gap: var(--space-sm); }
    .card > * { max-width: 100%; }
    .wide { align-self: stretch; }
    .line { margin: 0; display: flex; align-items: center; gap: var(--space-sm); color: var(--color-ink-2); }
    .post-copy { width: 100%; display: flex; flex-direction: column; align-items: flex-start; gap: var(--space-sm); }
    .post-copy .wide { width: 100%; }
    .note { margin: 0; max-width: 42rem; font-size: var(--type-sm); color: var(--color-ink-2); }
    .delayed { display: flex; flex-direction: column; align-items: flex-start; gap: var(--space-xs); }
    .lead { margin: 0; max-width: 42rem; color: var(--color-ink-2); }
    .blocker { margin: 0; max-width: 42rem; font-weight: 600; }
    .row { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-xs); }
    @media (max-width: 39.99rem) { .main-act .ui-btn--primary { width: 100%; } }
    .facts { margin: 0; overflow-wrap: anywhere; }
    .made { margin: 0; font-size: var(--type-sm); color: var(--color-ink-2); }
    .player { display: block; width: 100%; max-width: 20rem; max-height: 70dvh; aspect-ratio: 9 / 16; border-radius: var(--radius-control); background: var(--color-paper-3); }
    .earlier { margin: 0; padding: 0; list-style: none; }
    .earlier li { padding: var(--space-md) 0; }
    .earlier li + li { border-top: 1px solid var(--color-rule); }
    .earlier li:first-child { padding-top: var(--space-xs); }
    .confirm { padding: var(--space-md); border: 1px solid color-mix(in oklab, var(--color-negative) 45%, transparent); border-radius: var(--radius-control); max-width: 28rem; }
    .confirm p { margin: 0; }
    .confirm p + p { margin-top: var(--space-3xs); font-size: var(--type-sm); color: var(--color-ink-2); }
    .confirm .row { margin-top: var(--space-sm); }
    .danger { color: var(--color-negative); }
  `],
  template: `
    <section class="video" aria-labelledby="video-heading" data-testid="video-panel">
      <h2 id="video-heading" tabindex="-1" class="vh">Make the video</h2>

      <!-- Said once, politely, when a video finishes, fails or is removed. -->
      <p class="sr-only" role="status" data-testid="announcement">{{ announcement() }}</p>

      @if (loading()) {
        <p role="status" class="line" data-testid="loading">
          <svg lucideIcon="loader-2" [size]="18" aria-hidden="true" class="ui-spin"></svg>
          Checking for videos from this plan…
        </p>
      } @else if (switchedOff()) {
        <app-story-problem [problem]="offProblem" />
      } @else {
        @if (loadProblem(); as p) {
          <app-story-problem [problem]="p" [polite]="true" actionLabel="Try again" (action)="reload()" />
        }

        @switch (view()) {
          @case ('active') {
            @if (latest(); as v) {
              <div class="ui-card card" data-testid="active">
                <h3 data-state-heading tabindex="-1">Making your video</h3>
                @if (followNotice()) {
                  <p class="note" data-testid="follow-notice">{{ followNotice() }}</p>
                }
                <div class="wide">
                  <app-story-video-progress [status]="v.status" [progress]="v.progress" [sceneCount]="sceneCount()" />
                </div>
                @if (v.delayedScene; as n) {
                  <div class="delayed" data-testid="delayed">
                    <p class="note">
                      Scene {{ n }}’s picture is slow to download. The photo library is limiting downloads right now. This may
                      clear on its own in a few minutes.
                    </p>
                    <button type="button" [class]="secondary" [disabled]="cancelling()" (click)="cancel(v, n)" data-testid="swap-picture">
                      Cancel and choose another picture for scene {{ n }}
                    </button>
                  </div>
                }
                @if (reconnecting()) {
                  <p class="note" data-testid="reconnecting">Can't reach the server right now. The video keeps being made. Trying again…</p>
                }
                @if (pollProblem(); as p) {
                  <app-story-problem class="wide" [problem]="p" actionLabel="Check again" (action)="checkAgain(v)" />
                }
                <p class="note">You can leave this page. The video keeps being made, and this page picks it up when you come back.</p>
                @if (actionProblem(); as ap) {
                  <app-story-problem class="wide" [problem]="ap.problem" />
                }
                <button type="button" [class]="secondary" [disabled]="cancelling()" [attr.aria-busy]="cancelling()" (click)="cancel(v)" data-testid="cancel">
                  @if (cancelling()) {
                    <svg lucideIcon="loader-2" [size]="16" aria-hidden="true" class="ui-spin"></svg>
                    Cancelling…
                  } @else {
                    Cancel the video
                  }
                </button>
              </div>
            }
          }

          @case ('failed') {
            @if (latest(); as v) {
              <div class="ui-card card" data-testid="failed">
                @if (cancelled()) {
                  <h3 data-state-heading tabindex="-1">You cancelled this video</h3>
                  <p class="lead">Nothing was kept. Make it again whenever you like.</p>
                } @else {
                  <h3 data-state-heading tabindex="-1" class="sr-only">The last video was not finished</h3>
                  <app-story-problem class="wide" [problem]="failureProblem()" [polite]="!justFailed()" />
                  @if (sceneToFix(); as n) {
                    <button type="button" [class]="secondary" (click)="goToScene.emit(n)" data-testid="go-to-scene">Go to scene {{ n }}</button>
                  }
                }
                @if (actionProblem(); as ap) {
                  <app-story-problem class="wide" [problem]="ap.problem" />
                }
                <button type="button" [class]="quiet" [disabled]="busyId() === v.jobId" (click)="remove(v, true)" data-testid="dismiss">
                  Remove this attempt
                </button>
              </div>
              <ng-container [ngTemplateOutlet]="makeForm" />
            }
          }

          @case ('done') {
            @if (latest(); as v) {
              <div class="ui-card card" data-testid="done">
                <h3 data-state-heading tabindex="-1">Your video is ready</h3>
                <ng-container [ngTemplateOutlet]="finished" [ngTemplateOutletContext]="{ $implicit: v, latest: true }" />
                @if (postCopyOn()) {
                  <div class="post-copy" data-testid="post-copy-host">
                    <button type="button" [class]="secondary" data-testid="post-copy-toggle" aria-controls="post-copy-region" [attr.aria-expanded]="postCopyOpen()" (click)="postCopyOpen.set(!postCopyOpen())">
                      {{ postCopyOpen() ? 'Hide post copy' : 'Post copy' }}
                    </button>
                    @if (postCopyOpen()) {
                      <div id="post-copy-region" class="wide">
                        <app-post-copy [target]="postCopyTarget(v)" />
                      </div>
                    }
                  </div>
                }
                <p class="note" data-testid="licence-note">
                  This is the finished video only. The pictures and clips in it stay under the Pexels and Pixabay licences. Neither requires a
                  credit in your video; the credit for each picture is under its scene above.
                </p>
              </div>
              @if (showForm()) {
                <ng-container [ngTemplateOutlet]="makeForm" />
              }
            }
          }

          @default {
            <ng-container [ngTemplateOutlet]="makeForm" />
          }
        }

        @if (earlier().length > 0) {
          <div class="ui-card" data-testid="earlier">
            <h3>Earlier videos from this plan</h3>
            <ul class="earlier">
              @for (v of earlier(); track v.jobId) {
                <li>
                  <ng-container [ngTemplateOutlet]="finished" [ngTemplateOutletContext]="{ $implicit: v, latest: false }" />
                </li>
              }
            </ul>
          </div>
        }
      }
    </section>

    <!-- The two choices and the button that starts the video. -->
    <ng-template #makeForm>
      <div class="ui-card card" data-testid="make-form">
        @if (view() === 'form') {
          <p class="lead">
            Choose a voice and how the captions look{{ musicLimits() ? ', and music if you want it' : '' }}, then make the
            video from this plan. It can take a few minutes. You can leave this page and come back.
          </p>
        } @else if (view() === 'done') {
          <h3>Make another version</h3>
        } @else {
          <h3>Make it again</h3>
        }

        @if (voices().length > 0) {
          <app-story-video-options
            class="wide"
            [language]="language()"
            [voices]="voices()"
            [value]="optionsWithVoices()"
            [speakers]="speakers()"
            [captions]="format() !== 'chat'"
            [disabled]="making()"
            (valueChange)="options.set($event)"
          />
        }
        @if (musicLimits(); as ml) {
          @if (music(); as ms) {
            <app-story-music-picker class="wide" [limits]="ml" [value]="ms" [disabled]="making()" (valueChange)="music.set($event)" />
          }
        }

        @if (reason()) {
          <p id="video-blocker" class="blocker" data-testid="blocker">{{ reason() }}</p>
        }
        @if (makeProblem(); as p) {
          <app-story-problem class="wide" [problem]="p" [actionLabel]="makeActionLabel(p)" (action)="onMakeProblemAction(p)" />
        }

        <div class="row wide main-act">
          <button
            type="button"
            [class]="primary"
            [disabled]="!!reason() || making()"
            [attr.aria-busy]="making()"
            [attr.aria-describedby]="reason() ? 'video-blocker' : null"
            (click)="make()"
            data-testid="make"
          >
            @if (making()) {
              <svg lucideIcon="loader-2" [size]="16" aria-hidden="true" class="ui-spin"></svg>
              Starting…
            } @else if (view() === 'done') {
              Make this version
            } @else if (view() === 'failed') {
              Make the video again
            } @else {
              Make the video
            }
          </button>
          @if (view() === 'done') {
            <button type="button" [class]="quiet" [disabled]="making()" (click)="closeForm()">Not now</button>
          }
        </div>

        @if (limits(); as l) {
          <p class="note" data-testid="limits-note">
            You can make {{ l.perDay }} videos a day, {{ l.maxActive }} at a time. A video that is cancelled or does not
            finish still counts.
          </p>
        }
      </div>
    </ng-template>

    <!-- A finished video: facts, then what can be done with it. -->
    <ng-template #finished let-v let-isLatest="latest">
      <div class="card" [attr.data-testid]="isLatest ? 'finished' : 'finished-earlier'" [attr.data-job]="v.jobId">
        <p class="facts">
          @if (v.totalSeconds) {
            <span data-testid="length">{{ length(v) }}</span>
            <span aria-hidden="true"> · </span>
          }
          <span>{{ v.voice }} voice</span>
          <span aria-hidden="true"> · </span>
          <span>{{ caption(v) }} captions</span>
          @if (v.music) {
            <span aria-hidden="true"> · </span>
            <span data-testid="music-fact">Music: {{ v.music.title }}</span>
          }
        </p>
        @if (v.music?.attribution) {
          <p class="made" data-testid="music-credit">
            Music credit: {{ v.music.attribution }}
            @if (v.music.warning) {
              <strong> {{ v.music.warning }}</strong>
            }
          </p>
        }
        <p class="made">
          Made {{ v.completedAt || v.createdAt | date: 'd MMM y, h:mm a' }}.
          @if (isStale(v)) {
            <span data-testid="stale-note"> The plan has changed since, so this video does not include the newest edits.</span>
          }
        </p>

        @if (watchId() === v.jobId && watchUrl()) {
          <video
            class="player"
            [src]="watchUrl()"
            controls
            playsinline
            preload="metadata"
            aria-label="Your finished video"
            (error)="onWatchError(v)"
            data-testid="player"
          ></video>
        }

        @if (actionProblem(); as ap) {
          @if (ap.jobId === v.jobId) {
            <app-story-problem class="wide" [problem]="ap.problem" />
          }
        }

        <div class="row">
          <button
            type="button"
            [class]="isLatest && !showForm() ? primary : secondary"
            [disabled]="busyId() === v.jobId"
            [attr.aria-busy]="busyId() === v.jobId && busyAction() === 'download'"
            (click)="download(v)"
            data-testid="download"
          >
            @if (busyId() === v.jobId && busyAction() === 'download') {
              <svg lucideIcon="loader-2" [size]="16" aria-hidden="true" class="ui-spin"></svg>
              Preparing…
            } @else {
              <svg lucideIcon="download" [size]="16" aria-hidden="true"></svg>
              Download MP4
            }
          </button>
          <button
            type="button"
            [class]="secondary"
            [disabled]="busyId() === v.jobId"
            [attr.aria-expanded]="watchId() === v.jobId"
            (click)="toggleWatch(v)"
            data-testid="watch"
          >
            {{ watchId() === v.jobId ? 'Hide the video' : 'Watch it here' }}
          </button>
          @if (isLatest && !showForm()) {
            <button type="button" [class]="secondary" (click)="openForm()" data-testid="another">Make another version</button>
          }
          <button
            type="button"
            [id]="'delete-' + v.jobId"
            [class]="quiet + ' danger'"
            [disabled]="busyId() === v.jobId"
            (click)="askDelete(v)"
            data-testid="delete"
          >
            Delete
          </button>
        </div>

        @if (confirming() === v.jobId) {
          <div role="group" aria-label="Confirm delete" class="confirm" (keydown.escape)="cancelDelete(v)" data-testid="confirm">
            <p><strong>Delete this video?</strong></p>
            <p>The file is removed for good. Your plan stays, and you can make another video from it.</p>
            <div class="row">
              <button type="button" [id]="'keep-' + v.jobId" [class]="secondary" (click)="cancelDelete(v)" data-testid="keep">Keep it</button>
              <button type="button" [class]="danger" [disabled]="busyId() === v.jobId" [attr.aria-busy]="busyId() === v.jobId && busyAction() === 'delete'" (click)="remove(v, false)" data-testid="confirm-delete">
                @if (busyId() === v.jobId && busyAction() === 'delete') {
                  <svg lucideIcon="loader-2" [size]="16" aria-hidden="true" class="ui-spin"></svg>
                  Deleting…
                } @else {
                  Delete the video
                }
              </button>
            </div>
          </div>
        }
      </div>
    </ng-template>
  `,
})
export class StoryVideoPanelComponent implements OnDestroy {
  private readonly service = inject(StoryVideoService);
  private readonly document = inject(DOCUMENT);
  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);

  /** The saved plan the video is made from. */
  readonly planId = input.required<string>();
  /** Its revision. The API refuses to make a video from any other. */
  readonly revision = input.required<number>();
  readonly language = input.required<string>();
  /** How many scenes the plan has, for "3 of 8 pictures done". 0 hides the count. */
  readonly sceneCount = input(0);
  /** The plan's format (#332). A dialogue or a chat has two speakers with a voice each. */
  readonly format = input<StoryFormat>('story');
  /** The speakers' names, in speaker order; empty when there are none. */
  readonly speakers = input<string[]>([]);
  /** Why a video cannot be made from this plan right now; empty when it can. */
  readonly blocker = input('');
  /** Milliseconds between checks on a video being made. */
  readonly pollMs = input(3000);

  /** The plan changed somewhere else; the page should reload it. */
  readonly planChanged = output<void>();
  /** A scene's number, when the failure is about its picture. */
  readonly goToScene = output<number>();
  /** The voice chosen for the video, so the scene previews use the same one (#326). */
  readonly voiceChange = output<string>();
  /** The speakers' voices, so each line is previewed in its own voice (#332). */
  readonly voicesChange = output<string[]>();

  protected readonly primary = PRIMARY;
  protected readonly secondary = SECONDARY;
  protected readonly quiet = QUIET;
  protected readonly danger = DANGER;

  protected readonly loading = signal(true);
  protected readonly loadProblem = signal<StoryPlanProblem | null>(null);
  protected readonly limits = signal<StoryVideoLimits | null>(null);
  protected readonly videos = signal<StoryVideo[]>([]);
  private readonly captionPref = inject(CaptionPreference);
  protected readonly options = signal<VideoOptions>({ voice: '', caption: this.captionPref.startingStyle() });
  protected readonly making = signal(false);
  protected readonly makeProblem = signal<StoryPlanProblem | null>(null);
  protected readonly cancelling = signal(false);
  protected readonly followNotice = signal('');
  protected readonly reconnecting = signal(false);
  protected readonly pollProblem = signal<StoryPlanProblem | null>(null);
  protected readonly showForm = signal(false);
  protected readonly announcement = signal('');
  /** True from a failure the person watched happen until the page is left. */
  protected readonly justFailed = signal(false);

  // What is being done to which video: download, delete, or the watch link.
  protected readonly busyId = signal('');
  protected readonly busyAction = signal<'download' | 'delete' | 'watch' | ''>('');
  protected readonly confirming = signal('');
  protected readonly watchId = signal('');
  protected readonly watchUrl = signal('');
  protected readonly actionProblem = signal<{ jobId: string; problem: StoryPlanProblem } | null>(null);

  protected readonly switchedOff = computed(() => this.limits()?.enabled === false);
  protected readonly latest = computed(() => this.videos()[0] ?? null);
  protected readonly view = computed<'form' | 'active' | 'failed' | 'done'>(() => {
    const v = this.latest();
    if (!v) return 'form';
    if (isActive(v.status)) return 'active';
    return v.status === 'completed' ? 'done' : 'failed';
  });
  protected readonly cancelled = computed(() => {
    const v = this.latest();
    return !!v && wasCancelled(v);
  });
  /** Finished videos other than the one on top, newest first. */
  protected readonly earlier = computed(() => this.videos().slice(1).filter((v) => v.status === 'completed'));
  protected readonly voices = computed(() => {
    const fromApi = this.limits()?.voices?.[this.language()];
    return fromApi && fromApi.length > 0 ? fromApi : (FALLBACK_VOICES[this.language()] ?? []);
  });
  /** What stops a video being made now: the page's reason, or a language no voice can read. */
  protected readonly reason = computed(() => {
    if (this.blocker()) return this.blocker();
    if (this.voices().length === 0) return 'Narration is available in English and Hindi. This story is in another language.';
    return this.musicLimits() ? musicBlocker(this.music()) : '';
  });
  /** What may be offered for music (#334); null while music is switched off. */
  protected readonly musicLimits = computed(() => {
    const m = this.limits()?.music;
    return m?.enabled ? m : null;
  });
  /** The music picker's state, kept here so it survives the form being drawn again. */
  protected readonly music = signal<MusicState | null>(null);
  /**
   * True when the form is what the person needs next: nothing is being made,
   * no video is finished, and a voice exists for the story's language. The page
   * uses it to offer "Make the video" in its rail and save bar (#304). It says
   * nothing about the plan itself (pictures, unsaved edits): that is `blocker`.
   */
  readonly startable = computed(
    () => !this.loading() && !this.switchedOff() && this.voices().length > 0 && (this.view() === 'form' || this.view() === 'failed'),
  );
  /** What the panel says when making videos is switched off on this site. */
  protected readonly offProblem = describeVideoProblem(
    new HttpErrorResponse({ status: 503, error: { code: 'UNAVAILABLE' } }),
    'make',
  );
  protected readonly failureProblem = computed<StoryPlanProblem>(() => {
    const v = this.latest();
    return {
      kind: 'failed',
      title: failureTitle(v),
      message: v?.error || 'Something went wrong on our side. Try again.',
      retryable: true,
    };
  });
  protected readonly sceneToFix = computed(() => {
    const v = this.latest();
    return v && v.errorCode && PICTURE_ERROR_CODES.includes(v.errorCode) ? sceneInMessage(v.error) : null;
  });

  private pollSub?: Subscription;
  private pollFailures = 0;
  private requests: Subscription[] = [];
  private lastStatus = '';
  private lastDelayed = 0;
  private readonly postCopyService = inject(PostCopyService);
  /** The finished video the post copy switch was last asked about. */
  private postCopyAsked = '';
  private readonly postCopyTargets = new Map<string, PostCopyTarget>();
  /** True when the server has post copy switched on, for the finished video on show. */
  protected readonly postCopyOn = signal(false);
  protected readonly postCopyOpen = signal(false);

  constructor() {
    effect(() => {
      const id = this.planId();
      untracked(() => this.load(id));
    });
    effect(() => {
      const voice = this.options().voice;
      untracked(() => this.voiceChange.emit(voice));
    });
    effect(() => {
      const voices = this.speakerVoices();
      untracked(() => this.voicesChange.emit(voices));
    });
    // Ask once per finished video whether post copy is on, so a button is never
    // shown for a feature that is off.
    effect(() => {
      const v = this.latest();
      const done = this.view() === 'done' && v ? v.jobId : '';
      untracked(() => {
        if (!done || done === this.postCopyAsked) return;
        this.postCopyAsked = done;
        this.postCopyOn.set(false);
        this.postCopyOpen.set(false);
        this.requests.push(
          this.postCopyService.view({ kind: 'story', videoId: done }).subscribe({
            next: (pc) => this.postCopyOn.set(pc.enabled),
            error: () => this.postCopyOn.set(false),
          }),
        );
      });
    });
  }

  /** One stable target per video, so the component below is not handed a new object each time. */
  protected postCopyTarget(v: StoryVideo): PostCopyTarget {
    let t = this.postCopyTargets.get(v.jobId);
    if (!t) {
      t = { kind: 'story', videoId: v.jobId };
      this.postCopyTargets.set(v.jobId, t);
    }
    return t;
  }

  ngOnDestroy(): void {
    this.pollSub?.unsubscribe();
    this.requests.forEach((s) => s.unsubscribe());
  }

  protected reload(): void {
    this.load(this.planId());
  }

  // ---------------------------------------------------------------------------
  // Loading, and following a video that is being made

  private load(planId: string): void {
    this.pollSub?.unsubscribe();
    this.loading.set(true);
    this.loadProblem.set(null);
    this.requests.push(
      this.service.getLimits().subscribe({
        next: (l) => {
          if (l && typeof l.perDay === 'number') this.limits.set(l);
          if (l?.music?.enabled && !this.music()) this.music.set(musicOff(l.music.defaultVolume));
          this.pickDefaultVoice();
        },
        error: () => this.pickDefaultVoice(),
      }),
      this.service.listForPlan(planId).subscribe({
        next: (list) => {
          this.videos.set(list.videos ?? []);
          this.loading.set(false);
          const v = this.latest();
          if (v) this.rememberChoices(v);
          if (v && isActive(v.status)) this.follow(v);
        },
        error: (err) => {
          this.loading.set(false);
          this.loadProblem.set(describeVideoProblem(err, 'load'));
        },
      }),
    );
  }

  private pickDefaultVoice(): void {
    const voices = this.voices();
    if (voices.length > 0 && !voices.includes(this.options().voice)) {
      this.options.update((o) => ({ ...o, voice: voices[0] }));
    }
  }

  /**
   * The two speakers' voices: what was chosen, or the first two of the
   * language, so the speakers start out sounding different. Empty without speakers.
   */
  protected readonly optionsWithVoices = computed(() => {
    const voices = this.speakerVoices();
    return voices.length ? { ...this.options(), voices } : this.options();
  });
  protected readonly speakerVoices = computed(() => {
    if (this.speakers().length !== 2) return [];
    const voices = this.voices();
    const chosen = this.options().voices;
    return [0, 1].map((i) => (chosen?.[i] && voices.includes(chosen[i]) ? chosen[i] : (voices[i] ?? voices[0] ?? '')));
  });

  /** A retry starts from what the last attempt used. */
  private rememberChoices(v: StoryVideo): void {
    const caption = withSavedStyle(v.caption);
    const voice = this.voices().includes(v.voice) ? v.voice : this.options().voice;
    this.options.set({ voice, caption });
  }

  private follow(v: StoryVideo): void {
    this.pollFailures = 0;
    this.reconnecting.set(false);
    this.pollProblem.set(null);
    this.lastStatus = v.status;
    this.schedule(v.jobId, this.pollMs());
  }

  private schedule(jobId: string, delay: number): void {
    this.pollSub?.unsubscribe();
    this.pollSub = timer(delay)
      .pipe(switchMap(() => this.service.get(jobId)))
      .subscribe({
        next: (v) => {
          this.pollFailures = 0;
          this.reconnecting.set(false);
          this.pollProblem.set(null);
          this.replace(v);
          if (v.status !== this.lastStatus) {
            this.lastStatus = v.status;
            this.say(v);
          }
          this.sayDelay(v);
          if (isActive(v.status)) this.schedule(jobId, this.pollMs());
        },
        error: (err) => {
          if (err?.status === 404) {
            // Deleted somewhere else.
            this.videos.update((list) => list.filter((x) => x.jobId !== jobId));
            return;
          }
          this.pollFailures += 1;
          if (this.pollFailures >= MAX_POLL_FAILURES) {
            this.reconnecting.set(false);
            this.pollProblem.set(describeVideoProblem(err, 'check'));
            return;
          }
          this.reconnecting.set(true);
          this.schedule(jobId, Math.min(this.pollMs() * 2 ** this.pollFailures, MAX_POLL_DELAY_MS));
        },
      });
  }

  protected checkAgain(v: StoryVideo): void {
    this.follow(v);
  }

  /** Keeps a video's place in the list and swaps in the newer copy. */
  private replace(v: StoryVideo): void {
    this.videos.update((list) => (list.some((x) => x.jobId === v.jobId) ? list.map((x) => (x.jobId === v.jobId ? v : x)) : [v, ...list]));
  }

  /** Said once when a picture starts being slow, and again only if a different scene does. */
  private sayDelay(v: StoryVideo): void {
    const n = v.delayedScene ?? 0;
    if (n > 0 && n !== this.lastDelayed) {
      this.announcement.set(`Scene ${n}’s picture is slow to download. You can wait, or cancel and choose another picture for it.`);
    }
    this.lastDelayed = n;
  }

  private say(v: StoryVideo): void {
    if (v.status === 'completed') this.announcement.set('Your video is ready.');
    else if (v.status === 'failed') {
      this.justFailed.set(true);
      this.announcement.set(wasCancelled(v) ? 'The video was cancelled.' : `The video was not finished. ${v.error ?? ''}`.trim());
    }
  }

  // ---------------------------------------------------------------------------
  // Making a video

  protected make(): void {
    if (this.reason() || this.making()) return;
    this.makeProblem.set(null);
    this.actionProblem.set(null);
    this.making.set(true);
    const { voice, caption } = this.options();
    const voices = this.speakerVoices();
    const base = voices.length
      ? { planId: this.planId(), revision: this.revision(), voice: voices[0], voices, caption: captionPayload(caption) }
      : { planId: this.planId(), revision: this.revision(), voice, caption: captionPayload(caption) };
    const music = this.musicLimits() ? musicChoiceOf(this.music()) : null;
    const request = music ? { ...base, music } : base;
    this.requests.push(
      this.service.create(request).subscribe({
        next: (v) => {
          this.captionPref.save(caption);
          this.making.set(false);
          this.showForm.set(false);
          this.justFailed.set(false);
          this.followNotice.set('');
          this.replace(v);
          this.follow(v);
          this.focusState();
        },
        error: (err) => {
          this.making.set(false);
          const problem = describeVideoProblem(err, 'make');
          if (problem.kind === 'already_running' && problem.jobId) {
            this.followExisting(problem.jobId);
            return;
          }
          this.makeProblem.set(problem);
        },
      }),
    );
  }

  /** The plan already has a video in the making (another tab): show that one. */
  private followExisting(jobId: string): void {
    this.requests.push(
      this.service.get(jobId).subscribe({
        next: (v) => {
          this.showForm.set(false);
          this.replace(v);
          this.followNotice.set('A video was already being made from this plan, so this is that one.');
          if (isActive(v.status)) this.follow(v);
          this.focusState();
        },
        error: (err) => this.makeProblem.set(describeVideoProblem(err, 'make')),
      }),
    );
  }

  protected makeActionLabel(p: StoryPlanProblem): string {
    if (p.kind === 'stale') return 'Reload the plan';
    return p.retryable ? 'Try again' : '';
  }

  protected onMakeProblemAction(p: StoryPlanProblem): void {
    if (p.kind === 'stale') {
      this.makeProblem.set(null);
      this.planChanged.emit();
    } else {
      this.make();
    }
  }

  /**
   * Brings the panel into view and moves focus to its heading, so the voice and
   * caption choices are next. It starts nothing: no video is made until the
   * person presses "Make the video" in the form.
   */
  reveal(): void {
    this.host.nativeElement.querySelector('section')?.scrollIntoView({ block: 'start' });
    afterNextRender(() => this.host.nativeElement.querySelector<HTMLElement>('#video-heading')?.focus({ preventScroll: true }), {
      injector: this.injector,
    });
  }

  protected openForm(): void {
    this.showForm.set(true);
  }

  protected closeForm(): void {
    this.showForm.set(false);
    this.makeProblem.set(null);
  }

  // ---------------------------------------------------------------------------
  // Cancel, download, watch, delete

  /**
   * Cancels the video being made. With `thenScene`, the person then goes to that
   * scene's picture button (#311), but only if the video really ended as
   * cancelled: if it had just finished, there is nothing to swap.
   */
  protected cancel(v: StoryVideo, thenScene = 0): void {
    if (this.cancelling()) return;
    this.cancelling.set(true);
    this.actionProblem.set(null);
    this.requests.push(
      this.service.cancel(v.jobId).subscribe({
        next: (updated) => {
          this.cancelling.set(false);
          this.pollSub?.unsubscribe();
          this.reconnecting.set(false);
          this.pollProblem.set(null);
          this.lastStatus = updated.status;
          this.replace(updated);
          this.say(updated);
          // Going to the scene takes focus there; the heading must not take it back.
          if (thenScene > 0 && updated.status === 'failed' && wasCancelled(updated)) this.goToScene.emit(thenScene);
          else this.focusState();
        },
        error: (err) => {
          this.cancelling.set(false);
          this.actionProblem.set({ jobId: v.jobId, problem: describeVideoProblem(err, 'cancel') });
        },
      }),
    );
  }

  /** Asks for a fresh link and calls `then` with it. Links expire, so none is kept. */
  private withLink(v: StoryVideo, action: 'download' | 'watch', context: VideoContext, then: (url: string, filename: string) => void): void {
    if (this.busyId()) return;
    this.busyId.set(v.jobId);
    this.busyAction.set(action);
    this.actionProblem.set(null);
    this.requests.push(
      this.service.download(v.jobId).subscribe({
        next: (d) => {
          this.busyId.set('');
          this.busyAction.set('');
          then(d.url, d.filename);
        },
        error: (err) => {
          this.busyId.set('');
          this.busyAction.set('');
          this.actionProblem.set({ jobId: v.jobId, problem: describeVideoProblem(err, context) });
        },
      }),
    );
  }

  protected download(v: StoryVideo): void {
    this.withLink(v, 'download', 'download', (url, filename) => {
      const a = this.document.createElement('a');
      a.href = url;
      a.download = filename;
      a.rel = 'noopener';
      a.style.display = 'none';
      this.document.body.appendChild(a);
      a.click();
      a.remove();
    });
  }

  protected toggleWatch(v: StoryVideo): void {
    if (this.watchId() === v.jobId) {
      this.watchId.set('');
      this.watchUrl.set('');
      return;
    }
    this.withLink(v, 'watch', 'download', (url) => {
      this.watchId.set(v.jobId);
      this.watchUrl.set(url);
    });
  }

  /** The link expired while the page was open, or the file is gone. */
  protected onWatchError(v: StoryVideo): void {
    this.watchId.set('');
    this.watchUrl.set('');
    this.actionProblem.set({
      jobId: v.jobId,
      problem: {
        kind: 'failed',
        title: "The video couldn't be played here",
        message: 'The link may have expired. Choose "Watch it here" again, or download the file.',
        retryable: true,
      },
    });
  }

  protected askDelete(v: StoryVideo): void {
    this.actionProblem.set(null);
    this.confirming.set(v.jobId);
    afterNextRender(() => this.document.getElementById(`keep-${v.jobId}`)?.focus(), { injector: this.injector });
  }

  protected cancelDelete(v: StoryVideo): void {
    this.confirming.set('');
    afterNextRender(() => this.document.getElementById(`delete-${v.jobId}`)?.focus(), { injector: this.injector });
  }

  /** `quiet` is for removing a failed attempt, which needs no confirmation: nothing is lost. */
  protected remove(v: StoryVideo, quiet: boolean): void {
    if (this.busyId()) return;
    this.busyId.set(v.jobId);
    this.busyAction.set('delete');
    this.actionProblem.set(null);
    this.requests.push(
      this.service.remove(v.jobId).subscribe({
        next: () => {
          this.busyId.set('');
          this.busyAction.set('');
          this.confirming.set('');
          if (this.watchId() === v.jobId) {
            this.watchId.set('');
            this.watchUrl.set('');
          }
          this.videos.update((list) => list.filter((x) => x.jobId !== v.jobId));
          this.showForm.set(false);
          this.announcement.set(quiet ? 'The attempt was removed.' : 'The video was deleted.');
          this.focusState();
        },
        error: (err) => {
          this.busyId.set('');
          this.busyAction.set('');
          this.actionProblem.set({ jobId: v.jobId, problem: describeVideoProblem(err, 'delete') });
        },
      }),
    );
  }

  // ---------------------------------------------------------------------------

  protected length(v: StoryVideo): string {
    return formatLength(v.totalSeconds ?? 0);
  }

  protected caption(v: StoryVideo): string {
    return captionLabel(v.caption);
  }

  /** Made from an earlier version of the plan than the one on screen. */
  protected isStale(v: StoryVideo): boolean {
    return v.planRevision !== this.revision();
  }

  /** After the person's own action changes what is on screen, put focus on the new heading. */
  private focusState(): void {
    afterNextRender(
      () => {
        const root = this.host.nativeElement;
        (root.querySelector<HTMLElement>('[data-state-heading]') ?? root.querySelector<HTMLElement>('#video-heading'))?.focus();
      },
      { injector: this.injector },
    );
  }
}

function failureTitle(v: StoryVideo | null): string {
  if (v?.errorCode && MUSIC_ERROR_CODES.includes(v.errorCode)) return "The music can't be used";
  switch (v?.errorCode) {
    case 'TIMED_OUT':
      return 'The video took too long';
    case 'NARRATION_TOO_LONG':
      return 'The narration is too long';
    case 'MEDIA_UNAVAILABLE':
    case 'MEDIA_INVALID':
      return 'A picture can no longer be used';
    default:
      return "The video wasn't finished";
  }
}
