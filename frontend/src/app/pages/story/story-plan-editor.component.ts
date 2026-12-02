import { DOCUMENT, NgTemplateOutlet } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  HostListener,
  Injector,
  OnDestroy,
  OnInit,
  afterNextRender,
  computed,
  inject,
  signal,
  viewChild,
} from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { LucideDynamicIcon } from '@lucide/angular';
import { Subscription } from 'rxjs';
import { NavbarComponent } from '../../shared/components/navbar/navbar.component';
import { setPageSeo, setRobots, ROBOTS_NOINDEX } from '../../shared/seo';
import { StoryAttributionComponent } from './story-attribution.component';
import { StoryMediaPickerComponent } from './story-media-picker.component';
import { SceneMediaView, currentRef, sceneMediaView } from './story-plan-edits';
import {
  WorkingPlan,
  buildWorkingEdits,
  mergeScenes,
  moveScene,
  opsToSend,
  pickFor,
  removalFor,
  sceneEdited,
  splitScene,
  startWorking,
  structureChanged,
  StructureResult,
  withNarration,
} from './story-plan-structure';
import { StoryPlanProblem, describeProblem } from './story-plan-problem';
import { DEFAULT_STORY_PLAN_LIMITS, MediaRef, PlanScene, StockAsset, StoryPlanLimits, StoryPlanRecord, toMediaRef } from './story-plan.models';
import { formatOf, hasSpeakers, isVerbatim, lineWord } from './story-formats';
import { StoryFormatPreviewComponent } from './story-format-preview.component';
import { BackgroundEdit } from './story-plan.service';
import { StoryPlanService } from './story-plan.service';
import { StoryProblemComponent } from './story-problem.component';
import { StoryVoicePreview } from './story-voice-preview';
import { SceneTools, StorySceneCardComponent } from './story-scene-card.component';
import { StoryVideoPanelComponent } from './story-video-panel.component';
import { videoBlocker } from './story-video-blockers';

/**
 * The plan for one story: the hook, then each scene with its narration and its
 * picture. Narration is edited in place and pictures are chosen from search
 * results; everything is saved together, against the revision that was loaded,
 * so an edit made from an old copy is refused instead of overwriting a newer one.
 */
type ScenePicture = 'chosen' | 'picked' | 'missing' | 'problem' | 'line';

/** A background change not saved yet (#332). */
type BackgroundPending = { kind: 'set'; asset: StockAsset } | { kind: 'clear' } | null;

/** The picker's target when it is choosing the background, not a scene. */
const BACKGROUND = -2;

@Component({
  selector: 'app-story-plan-editor',
  standalone: true,
  changeDetection: ChangeDetectionStrategy.OnPush,
  providers: [StoryVoicePreview],
  imports: [
    NgTemplateOutlet,
    RouterLink,
    LucideDynamicIcon,
    NavbarComponent,
    StoryAttributionComponent,
    StoryMediaPickerComponent,
    StoryProblemComponent,
    StorySceneCardComponent,
    StoryVideoPanelComponent,
    StoryFormatPreviewComponent,
  ],
  styles: [`
    :host { display: block; }
    .back { display: inline-flex; align-items: center; min-height: 44px; font-size: var(--type-sm); align-self: flex-start; }
    .loading { margin: 0; display: flex; align-items: center; gap: var(--space-sm); color: var(--color-ink-2); }
    .stack { display: flex; flex-direction: column; gap: var(--space-md); max-width: 36rem; }
    .editor { display: grid; gap: var(--space-lg); grid-template-columns: minmax(0, 1fr); }
    .intro, .work { display: flex; flex-direction: column; gap: var(--space-md); min-width: 0; }
    /* The heading takes focus on load so screen readers start here; it is not a control, so no ring. */
    h1:focus, h1:focus-visible { outline: none; }
    .hook-label { margin: 0; font-size: var(--type-sm); font-weight: 600; color: var(--color-ink-2); }
    .hook { margin: var(--space-2xs) 0 0; font-family: var(--font-display); font-size: var(--type-xl); line-height: 1.3; overflow-wrap: anywhere; }
    .summary { margin: var(--space-sm) 0 0; font-size: var(--type-sm); color: var(--color-ink-2); }
    .notes h2 { margin: 0; display: flex; align-items: center; gap: var(--space-xs); font-size: var(--type-md); font-weight: 600; }
    .notes ul { margin: var(--space-xs) 0 0; padding-left: var(--space-lg); list-style: disc; color: var(--color-ink-2); font-size: var(--type-sm); }
    .notes li + li { margin-top: var(--space-3xs); }
    .scenes { margin: 0; padding: 0; list-style: none; display: flex; flex-direction: column; gap: var(--space-md); }
    .rail { display: flex; flex-direction: column; gap: var(--space-md); min-width: 0; }
    .idx-title { margin: 0 0 var(--space-2xs); font-size: var(--type-sm); font-weight: 600; color: var(--color-ink-2); }
    .idx { margin: 0; padding: 0 0 var(--space-3xs); list-style: none; display: flex; gap: var(--space-xs); overflow-x: auto; overscroll-behavior-x: contain; }
    .idx button { position: relative; display: inline-flex; align-items: center; gap: var(--space-xs); min-height: 44px; padding: 0 var(--space-sm); white-space: nowrap; border: 1px solid var(--color-rule); border-radius: var(--radius-pill); background: var(--app-card); color: var(--color-ink); font: 500 var(--type-sm)/1.2 var(--font-body); cursor: pointer; transition: background-color var(--dur-short) var(--ease-out), border-color var(--dur-short) var(--ease-out); }
    .idx button:hover { background: var(--color-paper-3); }
    .idx button[aria-current='true'] { border-color: var(--color-accent); box-shadow: inset 0 0 0 1px var(--color-accent); font-weight: 600; }
    .idx .ok { color: var(--color-positive); }
    .idx .miss { color: var(--color-ink-2); }
    .idx .auto { color: var(--color-accent); }
    .idx .bad { color: var(--color-negative); }
    .word, .ed > span { position: absolute; width: 1px; height: 1px; margin: -1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
    .ed { display: inline-flex; align-items: center; }
    .ed::before { content: ''; width: 0.5rem; height: 0.5rem; border-radius: 50%; background: var(--color-caution); }
    .save { display: flex; flex-direction: column; gap: var(--space-sm); }
    .save-row { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-sm); }
    .save-status { margin: 0 auto 0 0; font-size: var(--type-sm); }
    .saved { display: inline-flex; align-items: center; gap: var(--space-xs); font-weight: 600; color: var(--color-positive); }
    .muted { color: var(--color-ink-2); }
    .sr { position: absolute; width: 1px; height: 1px; margin: -1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
    .bar { position: sticky; bottom: 0; z-index: 10; margin-inline: calc(-1 * var(--space-md)); padding: var(--space-sm) var(--space-md); border-top: 1px solid var(--color-rule); background: var(--app-page); }
    @media (min-width: 40rem) { .bar { margin-inline: calc(-1 * var(--space-lg)); padding-inline: var(--space-lg); } }
    .bar .save { max-height: 50dvh; overflow-y: auto; }
    @media (min-width: 64rem) {
      .editor { grid-template-columns: minmax(0, 1fr) 17rem; grid-template-areas: 'intro rail' 'work rail'; align-items: start; }
      .intro { grid-area: intro; }
      .work { grid-area: work; }
      .rail { grid-area: rail; position: sticky; top: calc(56px + var(--space-md)); max-height: calc(100dvh - 56px - 2 * var(--space-md)); }
      .rail nav { display: flex; flex-direction: column; min-height: 0; flex: 1 1 auto; }
      .idx { flex-direction: column; overflow-x: visible; overflow-y: auto; padding: 2px; }
      .idx button { width: 100%; border-radius: var(--radius-control); }
      .word { position: static; width: auto; height: auto; margin: 0 0 0 auto; overflow: visible; clip: auto; font-size: var(--type-xs); font-weight: 400; color: var(--color-ink-2); }
      .rail .save { flex: none; }
      .rail .save .ui-btn { flex: 1 1 auto; }
    }
    @media (prefers-reduced-motion: reduce) { .idx button { transition: none; } }
    .bg { display: grid; gap: var(--space-md); grid-template-columns: minmax(0, 1fr); }
    @media (min-width: 40rem) { .bg { grid-template-columns: 270px minmax(0, 1fr); align-items: start; } }
    .bg h2 { margin: 0; font-size: var(--type-md); font-weight: 600; }
    .bg-text { display: flex; flex-direction: column; gap: var(--space-xs); min-width: 0; }
    .bg-text p { margin: 0; font-size: var(--type-sm); color: var(--color-ink-2); }
    .bg-credit a { display: inline-flex; align-items: center; min-height: 44px; overflow-wrap: anywhere; }
    .bg-acts { display: flex; flex-wrap: wrap; gap: var(--space-xs); }
  `],
  template: `
    <div class="ui-app">
      <app-navbar></app-navbar>
      <main id="main" class="ui-app-main hm">
        <a routerLink="/story" class="ui-link back">Plan another video</a>

        @if (loading()) {
          <p role="status" class="loading">
            <svg lucideIcon="loader-2" [size]="18" aria-hidden="true" class="ui-spin"></svg>
            Loading your plan…
          </p>
        } @else if (loadProblem(); as p) {
          <div class="stack">
            <h1 class="ui-h1">Your video plan</h1>
            <app-story-problem [problem]="p" [actionLabel]="p.retryable ? 'Try again' : ''" (action)="load()" />
            @if (!p.retryable) {
              <a routerLink="/story" class="ui-btn ui-btn--primary" style="align-self: flex-start">Plan a new video</a>
            }
          </div>
        } @else if (record(); as rec) {
          @if (rec.plan; as plan) {
            <div class="editor">
              <div class="intro">
                <div>
                  <h1 #heading tabindex="-1" class="ui-h1">Your video plan</h1>
                  <p class="ui-lead">
                    @if (verbatim()) {
                      Check each {{ unit().toLowerCase() }} and choose a background for the video. Saving keeps your plan. When it
                      looks right, make the video below the last {{ unit().toLowerCase() }}.
                    } @else {
                      Check each scene, change the narration, and choose a picture for it. Saving keeps your plan. When it looks
                      right, make the video below the last scene.
                    }
                  </p>
                </div>

                @if (verbatim()) {
                  <section class="ui-card bg" aria-labelledby="bg-label" data-testid="background">
                    <app-story-format-preview
                      [format]="format()"
                      [title]="plan.title ?? ''"
                      [speakers]="speakerNames()"
                      [lines]="previewLines()"
                      [backgroundUrl]="backgroundAsset()?.previewUrl ?? ''"
                      [language]="plan.language"
                    />
                    <div class="bg-text">
                      <h2 id="bg-label">Background</h2>
                      <p data-testid="background-state">
                        @switch (backgroundState()) {
                          @case ('asset') { One {{ backgroundAsset()?.type === 'video' ? 'clip' : 'photo' }} plays behind the whole video. }
                          @case ('unavailable') { The photo library no longer has this background. Choose another. }
                          @case ('error') { The background could not be loaded. Try again later, or choose another. }
                          @default { No background yet. Choose a clip or a photo to play behind the whole video. }
                        }
                        @if (backgroundPending()) {
                          <span data-testid="background-edited"> Not saved yet.</span>
                        }
                      </p>
                      @if (backgroundAsset(); as a) {
                        <p class="bg-credit">
                          <a [href]="a.pageUrl" target="_blank" rel="noopener noreferrer" class="ui-link">{{ a.credit }}<span class="sr"> (opens in a new tab)</span></a>
                        </p>
                      }
                      @if (plan.speakers?.length) {
                        <p data-testid="speakers">Speakers: {{ speakerNames().join(' and ') }}</p>
                      }
                      <div class="bg-acts">
                        <button type="button" id="background-choose" class="ui-btn ui-btn--secondary" [disabled]="saving()" (click)="openBackgroundPicker()">
                          <svg lucideIcon="image" [size]="16" aria-hidden="true"></svg>
                          {{ backgroundState() === 'none' ? 'Choose background' : 'Replace background' }}
                        </button>
                        @if (backgroundState() !== 'none') {
                          <button type="button" class="ui-btn ui-btn--quiet" [disabled]="saving()" (click)="removeBackground()">
                            <svg lucideIcon="trash-2" [size]="16" aria-hidden="true"></svg>
                            Remove background
                          </button>
                        }
                      </div>
                    </div>
                  </section>
                }

                <section class="ui-card" aria-labelledby="hook-label">
                  <h2 id="hook-label" class="hook-label">{{ format() === 'reddit' ? 'Title' : 'Opening line' }}</h2>
                  <p class="hook" [attr.lang]="plan.language">{{ format() === 'reddit' ? plan.title : plan.hook }}</p>
                  <p class="summary" data-testid="summary">
                    {{ work().scenes.length }} {{ unit().toLowerCase() }}s, about {{ roundedSeconds(plan.totalSeconds) }} seconds. The limit is 90.
                    @if (structureDirty()) {
                      <span data-testid="length-note"> The length is worked out again when you save.</span>
                    }
                  </p>
                </section>

                @if (plan.warnings?.length) {
                  <section class="ui-alert ui-alert--warn notes" style="margin: 0" aria-labelledby="notes-label" data-testid="warnings">
                    <h2 id="notes-label">
                      <svg lucideIcon="triangle-alert" [size]="16" aria-hidden="true"></svg>
                      Notes about this plan
                    </h2>
                    <ul>
                      @for (w of plan.warnings; track $index) {
                        <li>{{ w }}</li>
                      }
                    </ul>
                  </section>
                }
              </div>

              <aside class="rail" aria-label="Scenes and saving">
                <nav aria-labelledby="index-title" data-testid="scene-index">
                  <h2 id="index-title" class="idx-title">{{ unit() }}s</h2>
                  <ol class="idx">
                    @for (item of indexItems(); track item.n) {
                      <li>
                        <button
                          type="button"
                          (click)="goToScene(item.n)"
                          [attr.aria-current]="currentScene() === item.n ? 'true' : null"
                          [attr.data-testid]="'index-scene-' + item.n"
                          [attr.data-picture]="item.picture"
                          [attr.data-edited]="item.edited"
                        >
                          @switch (item.picture) {
                            @case ('chosen') { <svg lucideIcon="check" [size]="16" aria-hidden="true" class="ok"></svg> }
                            @case ('picked') { <svg lucideIcon="wand-sparkles" [size]="16" aria-hidden="true" class="auto"></svg> }
                            @case ('missing') { <svg lucideIcon="image" [size]="16" aria-hidden="true" class="miss"></svg> }
                            @case ('line') { }
                            @default { <svg lucideIcon="triangle-alert" [size]="16" aria-hidden="true" class="bad"></svg> }
                          }
                          {{ unit() }} {{ item.n }}
                          <span class="word">{{ pictureWords[item.picture] }}</span>
                          @if (item.edited) {
                            <span class="ed" data-testid="index-edited"><span>, edited, not saved</span></span>
                          }
                        </button>
                      </li>
                    }
                  </ol>
                </nav>
                @if (wide()) {
                  <div class="ui-card">
                    <ng-container [ngTemplateOutlet]="saveBlock" />
                  </div>
                }
              </aside>

              <div class="work">
                <p class="sr" role="status" data-testid="structure-status">{{ structureAnnouncement() }}</p>
                @if (structureProblem(); as reason) {
                  <p class="ui-alert ui-alert--warn" role="alert" data-testid="structure-problem" style="margin: 0">{{ reason }}</p>
                }
                <ol class="scenes">
                  @for (ws of work().scenes; track $index; let i = $index) {
                    <li (focusin)="currentScene.set(i + 1)">
                      <app-story-scene-card
                        [index]="i"
                        [scene]="plan.scenes[ws.src]"
                        [narration]="ws.narration"
                        [media]="views()[i]"
                        [language]="plan.language"
                        [disabled]="saving()"
                        [edited]="isEdited(i)"
                        [tools]="verbatim() ? null : toolsFor(i)"
                        [lineOnly]="verbatim()"
                        [unit]="unit()"
                        [speaker]="speakerOf(plan.scenes[ws.src])"
                        [lengthPending]="ws.touched"
                        [voiceAvailable]="voicesOffered()"
                        [voice]="voicePreview.view(i)"
                        [voiceNote]="voiceNote()"
                        (hear)="hear(i)"
                        (narrationChange)="setNarration(i, $event)"
                        (move)="move(i, $event)"
                        (split)="split(i, $event)"
                        (merge)="merge(i)"
                        (choose)="openPicker(i)"
                        (remove)="removePicture(i)"
                      />
                    </li>
                  }
                </ol>

                <app-story-attribution [attributions]="rec.mediaAttributions ?? []" />

                <app-story-video-panel
                  #videoPanel
                  [planId]="rec.planId"
                  [revision]="rec.revision"
                  [language]="plan.language"
                  [sceneCount]="plan.scenes.length"
                  [blocker]="videoReason()"
                  [format]="format()"
                  [speakers]="speakerNames()"
                  (voiceChange)="previewVoice.set($event)"
                  (voicesChange)="previewVoices.set($event)"
                  (planChanged)="load()"
                  (goToScene)="focusScene($event)"
                />
              </div>
            </div>

            @if (!wide()) {
              <div class="bar">
                <ng-container [ngTemplateOutlet]="saveBlock" />
              </div>
            }
          }
        }
      </main>
    </div>

    <ng-template #saveBlock>
      <div class="save">
        @if (saveProblem(); as p) {
          <app-story-problem [problem]="p" [actionLabel]="saveActionLabel(p)" (action)="onSaveProblemAction(p)" />
        }
        <div class="save-row">
          <p role="status" class="save-status" data-testid="save-status">
            @if (saving()) {
              Saving…
            } @else if (dirty() && changedCount() === 0 && !structureDirty()) {
              The background has changes that are not saved
            } @else if (dirty() && changedCount() === 0) {
              The scene order has changes that are not saved
            } @else if (dirty()) {
              {{ changedCount() }} {{ unit().toLowerCase() }}{{ changedCount() === 1 ? ' has' : 's have' }} changes that are not saved
            } @else if (justSaved()) {
              <span class="saved">
                <svg lucideIcon="check" [size]="16" aria-hidden="true"></svg>
                Saved
              </span>
              @if (canMake()) {
                <span data-testid="ready"> Your plan is ready.</span>
              }
            } @else if (canMake()) {
              <span data-testid="ready">Your plan is ready.</span>
            } @else {
              <span class="muted">No changes yet</span>
            }
          </p>
          @if (dirty() && !saving()) {
            <button type="button" (click)="discard()" class="ui-btn ui-btn--secondary">Discard changes</button>
          }
          @if (canMake()) {
            <button type="button" (click)="showVideoPanel()" class="ui-btn ui-btn--primary" data-testid="make-video">
              <svg lucideIcon="film" [size]="16" aria-hidden="true"></svg>
              Make the video
            </button>
          }
          <button
            type="button"
            (click)="save()"
            [disabled]="!dirty() || saving()"
            [attr.aria-busy]="saving()"
            class="ui-btn"
            [class.ui-btn--primary]="!canMake()"
            [class.ui-btn--secondary]="canMake()"
          >
            @if (saving()) {
              <svg lucideIcon="loader-2" [size]="16" aria-hidden="true" class="ui-spin"></svg>
            }
            Save changes
          </button>
        </div>
      </div>
    </ng-template>

    <app-story-media-picker (picked)="onPicked($event)" />
  `,
})
export class StoryPlanEditorComponent implements OnInit, OnDestroy {
  private readonly route = inject(ActivatedRoute);
  private readonly service = inject(StoryPlanService);
  private readonly document = inject(DOCUMENT);
  private readonly injector = inject(Injector);
  private readonly picker = viewChild.required(StoryMediaPickerComponent);

  protected readonly loading = signal(true);
  protected readonly loadProblem = signal<StoryPlanProblem | null>(null);
  protected readonly record = signal<StoryPlanRecord | null>(null);
  /**
   * The scenes as the page shows them: their order, the narration as typed,
   * and picture changes not saved yet, plus the split, merge and move
   * operations that lead there from the saved plan (#326).
   */
  protected readonly work = signal<WorkingPlan>({ scenes: [], ops: [] });
  protected readonly structureAnnouncement = signal('');
  protected readonly structureProblem = signal('');
  protected readonly saving = signal(false);
  protected readonly saveProblem = signal<StoryPlanProblem | null>(null);
  protected readonly justSaved = signal(false);

  protected readonly edits = computed(() => {
    const rec = this.record();
    return rec ? buildWorkingEdits(rec, this.work()) : [];
  });
  /** The order or number of scenes differs from what is saved. */
  protected readonly structureDirty = computed(() => structureChanged(this.work(), this.record()?.plan?.scenes.length ?? 0));
  protected readonly changedCount = computed(() => {
    const edits = this.edits();
    return this.work().scenes.filter((w, i) => sceneEdited(edits[i], w)).length;
  });
  protected readonly dirty = computed(() => this.changedCount() > 0 || this.structureDirty() || this.backgroundPending() !== null);

  // Story formats (#332): a post, a dialogue or a chat has one background and no picture per line.
  protected readonly format = computed(() => formatOf(this.record()?.plan));
  protected readonly verbatim = computed(() => isVerbatim(this.format()));
  protected readonly unit = computed(() => lineWord(this.format()));
  protected readonly speakerNames = computed(() => (this.record()?.plan?.speakers ?? []).map((s) => s.name));
  protected readonly backgroundPending = signal<BackgroundPending>(null);
  /** The background as the page shows it: a pending pick first, then what is saved. */
  protected readonly backgroundState = computed<'asset' | 'unavailable' | 'error' | 'none'>(() => {
    const pending = this.backgroundPending();
    if (pending?.kind === 'set') return 'asset';
    if (pending?.kind === 'clear') return 'none';
    const rec = this.record();
    if (!rec?.plan?.background) return 'none';
    const item = rec.backgroundMedia;
    if (item?.asset) return 'asset';
    return item?.status === 'unavailable' ? 'unavailable' : 'error';
  });
  protected readonly backgroundAsset = computed(() => {
    const pending = this.backgroundPending();
    if (pending?.kind === 'set') return pending.asset;
    if (pending?.kind === 'clear') return null;
    return this.record()?.backgroundMedia?.asset ?? null;
  });
  /** The lines as typed, for the preview. */
  protected readonly previewLines = computed(() => {
    const plan = this.record()?.plan;
    return this.work().scenes.map((w) => ({ speaker: plan?.scenes[w.src]?.speaker ?? 0, text: w.narration }));
  });
  /** The two speakers' voices chosen in the video panel, for hearing a line in its own voice. */
  protected readonly previewVoices = signal<string[]>([]);
  protected readonly views = computed(() => {
    const rec = this.record();
    return this.work().scenes.map((w) => sceneMediaView(rec!, w.src, w.pending));
  });

  /**
   * The scene index: one entry per scene, read from what the page already holds
   * (the picture each scene shows and whether it has unsaved edits).
   */
  protected readonly indexItems = computed(() =>
    this.views().map((v, i) => ({
      n: i + 1,
      picture: this.pictureState(v),
      edited: this.isEdited(i),
    })),
  );
  protected readonly pictureWords: Record<ScenePicture, string> = {
    chosen: 'Picture chosen',
    picked: 'Picked for you',
    missing: 'No picture',
    problem: 'Picture problem',
    line: '',
  };
  /** The scene last moved to from the index or edited; 0 when none yet. */
  protected readonly currentScene = signal(0);
  /** Wide screens put the index and the save controls in a sticky rail; narrow ones keep the bottom bar. */
  protected readonly wide = signal(false);
  private wideQuery?: MediaQueryList;
  private readonly onWideChange = (e: MediaQueryListEvent) => this.wide.set(e.matches);

  /** Why a video cannot be made from this plan yet; empty when it can. */
  protected readonly videoReason = computed(() => {
    const rec = this.record();
    return rec ? videoBlocker(rec, this.dirty()) : '';
  });

  private readonly videoPanel = viewChild(StoryVideoPanelComponent);
  /**
   * "Make the video" is offered in the rail and the save bar when the plan is
   * saved and complete (no blocker) and the panel says nothing is in the way:
   * no video being made or finished, a voice for the language, making not
   * switched off (#304).
   */
  protected readonly canMake = computed(() => !!this.record()?.plan && !this.videoReason() && !!this.videoPanel()?.startable());

  private heading = viewChild<{ nativeElement: HTMLElement }>('heading');

  // Voice previews (#326): hear one scene before the video is made.
  protected readonly voicePreview = inject(StoryVoicePreview);
  private readonly planLimits = signal<StoryPlanLimits>(DEFAULT_STORY_PLAN_LIMITS);
  /** The voice chosen in the video panel; empty until it reports one. */
  protected readonly previewVoice = signal('');
  /** Buttons show only when the API has previews on and has not said otherwise. */
  protected readonly voicesOffered = computed(() => !!this.planLimits().voicePreview && this.voicePreview.available());
  /** How many new takes are left today, once that is known. */
  protected readonly voiceNote = computed(() => {
    const left = this.voicePreview.remaining();
    const limit = this.voicePreview.dailyLimit() ?? this.planLimits().voicePreviewsPerDay;
    if (left === null || !limit) return '';
    return `${left} of ${limit} new voice previews left today. Scenes you already heard are free.`;
  });
  private pickerScene = -1;
  private planId = '';
  private routeSub?: Subscription;
  private requestSub?: Subscription;

  ngOnInit(): void {
    setPageSeo(this.document, {
      title: 'Your video plan | Indifferent',
      description: 'Edit the narration and pictures of a planned video.',
      canonical: 'https://indifferent.fun/story/',
    });
    setRobots(this.document, ROBOTS_NOINDEX);
    const view = this.document.defaultView;
    if (view && typeof view.matchMedia === 'function') {
      this.wideQuery = view.matchMedia('(min-width: 64rem)');
      this.wide.set(this.wideQuery.matches);
      this.wideQuery.addEventListener('change', this.onWideChange);
    }
    // Public and cheap. If it fails the buttons simply do not show.
    this.service.getLimits().subscribe({ next: (l) => this.planLimits.set(l), error: () => undefined });
    this.routeSub = this.route.paramMap.subscribe((params) => {
      this.planId = params.get('id') ?? '';
      this.load();
    });
  }

  ngOnDestroy(): void {
    this.wideQuery?.removeEventListener('change', this.onWideChange);
    this.routeSub?.unsubscribe();
    this.requestSub?.unsubscribe();
  }

  /** Warns before the tab is closed or reloaded with edits that are not saved. */
  @HostListener('window:beforeunload', ['$event'])
  protected onBeforeUnload(event: BeforeUnloadEvent): void {
    if (this.dirty()) event.preventDefault();
  }

  /** Router guard: ask before leaving the page with edits that are not saved. */
  canLeave(): boolean {
    return !this.dirty() || this.document.defaultView!.confirm('You have changes that are not saved. Leave without saving?');
  }

  load(): void {
    this.requestSub?.unsubscribe();
    this.loading.set(true);
    this.loadProblem.set(null);
    this.requestSub = this.service.get(this.planId).subscribe({
      next: (rec) => {
        this.adopt(rec);
        this.loading.set(false);
        if (rec.status !== 'ready' || !rec.plan) {
          this.loadProblem.set(
            rec.status === 'failed'
              ? {
                  kind: 'not_ready',
                  title: "This plan didn't finish",
                  message: "The planner couldn't make a usable plan from that story. Start a new plan.",
                  retryable: false,
                }
              : {
                  kind: 'not_ready',
                  title: 'This plan was never finished',
                  message: 'It was interrupted before it was done. Start a new plan.',
                  retryable: false,
                },
          );
          return;
        }
        afterNextRender(() => this.heading()?.nativeElement.focus(), { injector: this.injector });
      },
      error: (err) => {
        this.loading.set(false);
        this.loadProblem.set(describeProblem(err, 'load'));
      },
    });
  }

  /** Plays the scene's narration as it is now (saved or not), or stops it. */
  protected hear(index: number): void {
    const rec = this.record();
    if (!rec) return;
    this.voicePreview.toggle({
      planId: rec.planId,
      revision: rec.revision,
      // The audio depends on the words alone, so a scene the saved plan lacks
      // (made by an unsaved split) is asked for as the last saved one.
      scene: Math.min(index, Math.max(0, (rec.plan?.scenes.length ?? 1) - 1)),
      text: this.work().scenes[index]?.narration ?? '',
      voice: this.voiceFor(index),
    });
  }

  /** A dialogue's or a chat's line is heard in its speaker's voice; anything else in the chosen voice. */
  private voiceFor(index: number): string {
    const plan = this.record()?.plan;
    const w = this.work().scenes[index];
    const speaker = w && plan ? plan.scenes[w.src]?.speaker : undefined;
    if (hasSpeakers(this.format()) && speaker) return this.previewVoices()[speaker - 1] ?? this.previewVoice();
    return this.previewVoice();
  }

  protected speakerOf(scene: PlanScene): string {
    return scene.speaker ? (this.speakerNames()[scene.speaker - 1] ?? '') : '';
  }

  /** Opens the picker for the background, searching with the words the plan suggested. */
  protected openBackgroundPicker(): void {
    const plan = this.record()?.plan;
    if (!plan) return;
    const search: PlanScene = {
      narration: '',
      description: '',
      keywords: plan.backgroundKeywords ?? [],
      mediaType: plan.backgroundType ?? 'video',
      duration: 0,
    };
    this.pickerScene = BACKGROUND;
    this.picker().open(search, 0, this.currentBackground());
  }

  private currentBackground(): MediaRef | null {
    const pending = this.backgroundPending();
    if (pending?.kind === 'set') return toMediaRef(pending.asset);
    if (pending?.kind === 'clear') return null;
    return this.record()?.plan?.background ?? null;
  }

  protected removeBackground(): void {
    this.justSaved.set(false);
    this.backgroundPending.set(this.record()?.plan?.background ? { kind: 'clear' } : null);
    afterNextRender(() => this.document.getElementById('background-choose')?.focus(), { injector: this.injector });
  }

  private backgroundEdit(): BackgroundEdit | undefined {
    const pending = this.backgroundPending();
    if (pending?.kind === 'set') return { media: toMediaRef(pending.asset) };
    if (pending?.kind === 'clear') return { clear: true };
    return undefined;
  }

  protected setNarration(index: number, text: string): void {
    this.justSaved.set(false);
    this.work.update((w) => withNarration(w, index, text));
  }

  protected toolsFor(index: number): SceneTools {
    const n = this.work().scenes.length;
    const lim = this.planLimits();
    return { up: index > 0, down: index < n - 1, split: n < lim.maxScenes, merge: index < n - 1 && n > lim.minScenes };
  }

  protected move(index: number, by: -1 | 1): void {
    this.structure(moveScene(this.work(), index, index + by), () => {
      const to = index + by;
      const n = this.work().scenes.length;
      // Keep the pressed button in reach: follow the scene, or use the other arrow at either end.
      const kind = by === -1 ? (to > 0 ? 'up' : 'down') : to < n - 1 ? 'down' : 'up';
      this.document.getElementById(`scene-${to + 1}-move-${kind}`)?.focus();
    });
  }

  protected split(index: number, at: number): void {
    const lim = this.planLimits();
    this.structure(splitScene(this.work(), index, at, lim), () =>
      this.document.getElementById(`scene-${index + 1}-narration`)?.focus(),
    );
  }

  protected merge(index: number): void {
    const lim = this.planLimits();
    this.structure(mergeScenes(this.work(), index, lim), () =>
      this.document.getElementById(`scene-${index + 1}-narration`)?.focus(),
    );
  }

  /** Applies a split, merge or move, or says why it cannot be done. */
  private structure(result: StructureResult, afterRender: () => void): void {
    if (!result.ok) {
      this.structureProblem.set(result.reason);
      this.structureAnnouncement.set('');
      return;
    }
    // The preview audio belongs to the old numbering.
    this.voicePreview.stop();
    this.justSaved.set(false);
    this.structureProblem.set('');
    this.structureAnnouncement.set(result.announce);
    this.work.set(result.plan);
    this.currentScene.set(0);
    afterNextRender(afterRender, { injector: this.injector });
  }

  protected openPicker(index: number): void {
    const rec = this.record();
    const w = this.work().scenes[index];
    const scene = w && rec?.plan?.scenes[w.src];
    if (!rec || !w || !scene) return;
    this.pickerScene = index;
    this.picker().open(scene, index + 1, currentRef(rec, w.src, w.pending));
  }

  protected onPicked(asset: StockAsset): void {
    const rec = this.record();
    if (rec && this.pickerScene === BACKGROUND) {
      this.justSaved.set(false);
      const saved = rec.plan?.background;
      const same = saved && saved.provider === asset.provider && saved.type === asset.type && saved.id === asset.id;
      this.backgroundPending.set(same ? null : { kind: 'set', asset });
      return;
    }
    if (!rec || this.pickerScene < 0) return;
    this.justSaved.set(false);
    this.work.update((w) => pickFor(rec, w, this.pickerScene, asset));
  }

  protected removePicture(index: number): void {
    const rec = this.record();
    if (!rec) return;
    this.justSaved.set(false);
    this.work.update((w) => removalFor(rec, w, index));
    // The button that was pressed is about to disappear: keep focus in the scene.
    afterNextRender(() => this.document.getElementById(`scene-${index + 1}-choose`)?.focus(), { injector: this.injector });
  }

  /** From the rail or the save bar: show the video panel, with its choices. Starts nothing. */
  protected showVideoPanel(): void {
    this.videoPanel()?.reveal();
  }

  /** Moves to a scene's picture button, for a failure that choosing another picture fixes. */
  protected focusScene(sceneNumber: number): void {
    this.currentScene.set(sceneNumber);
    this.document.getElementById(`scene-${sceneNumber}-choose`)?.focus();
  }

  /** From the scene index: move to the scene's heading, which scrolls it into view. */
  protected goToScene(sceneNumber: number): void {
    this.currentScene.set(sceneNumber);
    // Bring the scene's top under the navbar (its scroll-margin), then focus the heading without a second jump.
    this.document.getElementById(`scene-${sceneNumber}`)?.scrollIntoView({ block: 'start' });
    this.document.getElementById(`scene-${sceneNumber}-title`)?.focus({ preventScroll: true });
  }

  /** What the index says about a scene's picture. An auto-picked one is told apart so the user can see which to check. */
  private pictureState(v: SceneMediaView): ScenePicture {
    if (this.verbatim()) return 'line';
    if (v.state === 'none') return 'missing';
    if (v.state !== 'asset') return 'problem';
    return v.auto ? 'picked' : 'chosen';
  }

  protected isEdited(index: number): boolean {
    return sceneEdited(this.edits()[index], this.work().scenes[index]);
  }

  protected roundedSeconds(total: number): number {
    return Math.round(total);
  }

  protected save(): void {
    this.voicePreview.stop();
    const rec = this.record();
    if (!rec || this.saving() || !this.dirty()) return;
    this.saving.set(true);
    this.saveProblem.set(null);
    this.justSaved.set(false);
    this.requestSub?.unsubscribe();
    const ops = opsToSend(rec, this.work());
    const background = this.backgroundEdit();
    const request = background
      ? this.service.save(rec.planId, rec.revision, this.edits(), ops, background)
      : ops.length
        ? this.service.save(rec.planId, rec.revision, this.edits(), ops)
        : this.service.save(rec.planId, rec.revision, this.edits());
    this.requestSub = request.subscribe({
      next: (updated) => {
        this.adopt(updated);
        this.justSaved.set(true);
      },
      error: (err) => {
        // Everything typed and chosen stays, so the user can retry or copy it out.
        this.saveProblem.set(describeProblem(err, 'save'));
        this.saving.set(false);
      },
    });
  }

  protected discard(): void {
    const rec = this.record();
    if (rec) this.adopt(rec);
  }

  protected saveActionLabel(p: StoryPlanProblem): string {
    if (p.kind === 'stale') return 'Reload the latest plan';
    return p.retryable ? 'Try saving again' : '';
  }

  protected onSaveProblemAction(p: StoryPlanProblem): void {
    if (p.kind === 'stale') this.load();
    else this.save();
  }

  /** Makes a plan from the server the page's truth and drops all unsaved edits. */
  private adopt(rec: StoryPlanRecord): void {
    this.voicePreview.stop();
    this.record.set(rec);
    this.work.set(startWorking(rec));
    this.backgroundPending.set(null);
    this.structureProblem.set('');
    this.structureAnnouncement.set('');
    this.saving.set(false);
    this.saveProblem.set(null);
    this.justSaved.set(false);
  }
}
