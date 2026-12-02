import { DecimalPipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { LucideDynamicIcon } from '@lucide/angular';
import { SceneMediaView } from './story-plan-edits';
import { MAX_NARRATION_CHARS, PROVIDER_NAMES, PlanScene, charCount } from './story-plan.models';
import { IDLE_VOICE, VoiceView } from './story-voice-preview';

/** Which structure controls apply to one scene. */
export interface SceneTools {
  up: boolean;
  down: boolean;
  split: boolean;
  merge: boolean;
}

/**
 * One scene of the plan: its picture (with credit), and its narration to edit.
 * It holds no state of its own; the page owns the drafts and the pending
 * picture and passes them in.
 */
@Component({
  selector: 'app-story-scene-card',
  standalone: true,
  imports: [DecimalPipe, LucideDynamicIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [`
    :host { display: block; }
    article { scroll-margin-top: calc(56px + var(--space-md)); }
    header { display: flex; flex-wrap: wrap; align-items: baseline; justify-content: space-between; gap: var(--space-2xs) var(--space-md); }
    h3 { margin: 0; font-size: var(--type-lg); font-weight: 600; line-height: 1.25; }
    h3:focus { outline: none; }
    h3:focus-visible { outline: 2px solid var(--color-focus); outline-offset: 4px; border-radius: 2px; }
    .meta { margin: 0; display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-xs); font-size: var(--type-sm); color: var(--color-muted); }
    .edited { color: var(--color-caution); }
    .grid { margin-top: var(--space-md); display: grid; gap: var(--space-lg); }
    @media (min-width: 48rem) { .grid { grid-template-columns: 13rem minmax(0, 1fr); } }
    figure { margin: 0; min-width: 0; }
    .frame { display: flex; align-items: center; justify-content: center; width: 11rem; aspect-ratio: 3 / 4; overflow: hidden; border-radius: var(--radius-control); background: var(--color-paper-3); border: 1px solid var(--color-rule); }
    @media (min-width: 48rem) { .frame { width: 100%; } }
    .frame img, .frame video { width: 100%; height: 100%; object-fit: contain; display: block; }
    .state { margin: 0; padding: var(--space-sm); text-align: center; font-size: var(--type-sm); color: var(--color-ink); }
    .state svg { display: block; margin: 0 auto var(--space-2xs); color: var(--color-ink-2); }
    .picked { margin: var(--space-xs) 0 0; color: var(--color-ink-2); }
    figcaption { margin-top: var(--space-2xs); font-size: var(--type-sm); color: var(--color-ink-2); overflow-wrap: anywhere; }
    figcaption a { display: inline-flex; align-items: center; min-height: 44px; }
    .acts { margin-top: var(--space-xs); display: flex; flex-wrap: wrap; gap: var(--space-xs); }
    label { display: block; font-size: var(--type-sm); font-weight: 600; }
    textarea { margin-top: var(--space-2xs); min-height: 7rem; resize: vertical; line-height: 1.55; }
    .count { margin: var(--space-2xs) 0 0; font-size: var(--type-xs); color: var(--color-muted); }
    .voice { margin-top: var(--space-sm); display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-xs) var(--space-md); }
    .voice-note { margin: 0; font-size: var(--type-xs); color: var(--color-muted); }
    .voice-problem { margin: var(--space-xs) 0 0; font-size: var(--type-sm); color: var(--color-ink); display: flex; gap: var(--space-xs); align-items: flex-start; }
    .voice-problem svg { flex: none; margin-top: 2px; color: var(--color-ink-2); }
    .spin { animation: spin 1s linear infinite; }
    @keyframes spin { to { transform: rotate(360deg); } }
    @media (prefers-reduced-motion: reduce) { .spin { animation: none; } }
    .tools { margin-top: var(--space-md); padding-top: var(--space-sm); border-top: 1px solid var(--color-rule); }
    .tools-row { display: flex; flex-wrap: wrap; gap: var(--space-xs); }
    .tools-hint { margin: var(--space-2xs) 0 0; font-size: var(--type-xs); color: var(--color-muted); }
    .kw { margin: var(--space-sm) 0 0; font-size: var(--type-sm); color: var(--color-ink-2); }
    @media (min-width: 48rem) { .grid.one { grid-template-columns: minmax(0, 1fr); } }
    .who { font-weight: 400; color: var(--color-ink-2); }
    .sr { position: absolute; width: 1px; height: 1px; margin: -1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
  `],
  template: `
    <article class="ui-card" [id]="'scene-' + (index() + 1)" [attr.aria-labelledby]="titleId()">
      <header>
        <h3 [id]="titleId()" tabindex="-1">{{ unit() }} {{ index() + 1 }}@if (speaker()) {<span class="who" data-testid="speaker">, {{ speaker() }}</span>}</h3>
        <p class="meta">
          @if (lengthPending()) {
            <span data-testid="length-pending">Length is set when saved</span>
          } @else {
            <span>About {{ scene().duration | number: '1.0-1' }} s</span>
          }
          @if (edited()) {
            <span class="ui-pill edited" data-testid="edited">Edited, not saved</span>
          }
        </p>
      </header>

      <div class="grid" [class.one]="lineOnly()">
        @if (!lineOnly()) {
        <figure>
          <div class="frame">
            @switch (media().state) {
              @case ('asset') {
                @if (asset(); as a) {
                  @if (a.type === 'video' && a.playUrl) {
                    <video
                      [src]="a.playUrl"
                      [poster]="a.previewUrl ?? ''"
                      controls
                      muted
                      playsinline
                      preload="none"
                      [attr.aria-label]="'Preview clip for scene ' + (index() + 1)"
                    ></video>
                  } @else if (a.previewUrl) {
                    <img [src]="a.previewUrl" [alt]="a.alt || scene().description" />
                  } @else {
                    <p class="state">No preview available</p>
                  }
                }
              }
              @case ('unavailable') {
                <p class="state" data-testid="media-state">
                  <svg lucideIcon="circle-x" [size]="20" aria-hidden="true"></svg>
                  This picture is no longer available
                </p>
              }
              @case ('error') {
                <p class="state" data-testid="media-state">
                  <svg lucideIcon="triangle-alert" [size]="20" aria-hidden="true"></svg>
                  This picture could not be loaded
                </p>
              }
              @default {
                <p class="state" data-testid="media-state">
                  <svg lucideIcon="image" [size]="20" aria-hidden="true"></svg>
                  No picture chosen
                </p>
              }
            }
          </div>

          @if (picked()) {
            <p class="picked" data-testid="picked-label">
              <span class="ui-pill">
                <svg lucideIcon="wand-sparkles" [size]="14" aria-hidden="true"></svg>
                Picked for you
              </span>
              <span class="sr">. We chose this picture from the scene’s search words. Replace it if it doesn’t fit the scene.</span>
            </p>
          }

          <figcaption>
            @switch (media().state) {
              @case ('asset') {
                @if (asset(); as a) {
                  <a [href]="a.pageUrl" target="_blank" rel="noopener noreferrer" class="ui-link" data-testid="credit"
                    >{{ a.credit }}<span class="sr"> (opens in a new tab)</span></a
                  >
                }
              }
              @case ('unavailable') {
                {{ providerName() }} no longer has it. Choose another.
              }
              @case ('error') {
                Try again later, or choose another.
              }
              @default {
                Suggested: {{ scene().description }}
              }
            }
          </figcaption>

          <div class="acts">
            <button type="button" [id]="chooseId()" (click)="choose.emit()" [disabled]="disabled()" class="ui-btn ui-btn--secondary">
              <svg lucideIcon="image" [size]="16" aria-hidden="true"></svg>
              {{ media().state === 'none' ? 'Choose picture' : 'Replace picture' }}
              <span class="sr"> for scene {{ index() + 1 }}</span>
            </button>
            @if (media().state !== 'none') {
              <button type="button" (click)="remove.emit()" [disabled]="disabled()" class="ui-btn ui-btn--quiet">
                <svg lucideIcon="trash-2" [size]="16" aria-hidden="true"></svg>
                Remove picture
                <span class="sr"> from scene {{ index() + 1 }}</span>
              </button>
            }
          </div>
        </figure>
        }

        <div style="min-width: 0">
          <label [for]="textareaId()">{{ lineOnly() ? 'Words' : 'Narration' }}</label>
          <textarea
            #ta
            [id]="textareaId()"
            rows="5"
            [value]="narration()"
            (input)="onInput($event)"
            [readOnly]="disabled()"
            [attr.lang]="language()"
            [attr.maxlength]="maxChars"
            [attr.aria-describedby]="countId()"
            class="ui-field"
          ></textarea>
          <p [id]="countId()" class="count">{{ chars() }} of {{ maxChars }} characters</p>
          @if (voiceAvailable()) {
            <div class="voice" data-testid="voice">
              <button
                type="button"
                class="ui-btn ui-btn--secondary"
                data-testid="hear"
                [disabled]="disabled() || !canHear()"
                [attr.aria-busy]="voice().kind === 'loading'"
                (click)="hear.emit()"
              >
                @switch (voice().kind) {
                  @case ('loading') {
                    <svg lucideIcon="loader-2" [size]="16" class="spin" aria-hidden="true"></svg>
                    Making the voice
                  }
                  @case ('playing') {
                    <svg lucideIcon="square" [size]="16" aria-hidden="true"></svg>
                    Stop
                  }
                  @default {
                    <svg lucideIcon="volume-2" [size]="16" aria-hidden="true"></svg>
                    Hear this {{ unit().toLowerCase() }}
                  }
                }
                <span class="sr"> for {{ unit().toLowerCase() }} {{ index() + 1 }}</span>
              </button>
              @if (voiceNote()) {
                <p class="voice-note" data-testid="voice-note">{{ voiceNote() }}</p>
              }
            </div>
            <p class="sr" role="status" data-testid="voice-status">{{ voiceStatus() }}</p>
            @if (problem(); as p) {
              <p class="voice-problem" data-testid="voice-problem" role="alert">
                <svg [lucideIcon]="p.limit ? 'clock' : 'triangle-alert'" [size]="16" aria-hidden="true"></svg>
                {{ p.message }}
              </p>
            }
          }
          @if (tools(); as t) {
            <div class="tools" role="group" [attr.aria-label]="'Order and length of scene ' + (index() + 1)" data-testid="tools">
              <div class="tools-row">
                <button type="button" [id]="toolId('up')" class="ui-btn ui-btn--quiet" data-testid="move-up" [disabled]="disabled() || !t.up" (click)="move.emit(-1)">
                  <svg lucideIcon="chevron-up" [size]="16" aria-hidden="true"></svg>
                  Move up<span class="sr"> scene {{ index() + 1 }}</span>
                </button>
                <button type="button" [id]="toolId('down')" class="ui-btn ui-btn--quiet" data-testid="move-down" [disabled]="disabled() || !t.down" (click)="move.emit(1)">
                  <svg lucideIcon="chevron-down" [size]="16" aria-hidden="true"></svg>
                  Move down<span class="sr"> scene {{ index() + 1 }}</span>
                </button>
                <button type="button" class="ui-btn ui-btn--quiet" data-testid="split" [disabled]="disabled() || !t.split" [attr.aria-describedby]="splitHintId()" (click)="split.emit(ta.selectionStart)">
                  <svg lucideIcon="scissors" [size]="16" aria-hidden="true"></svg>
                  Split at cursor<span class="sr"> in scene {{ index() + 1 }}</span>
                </button>
                <button type="button" class="ui-btn ui-btn--quiet" data-testid="merge" [disabled]="disabled() || !t.merge" (click)="merge.emit()">
                  <svg lucideIcon="merge" [size]="16" aria-hidden="true"></svg>
                  Merge with next<span class="sr"> scene after scene {{ index() + 1 }}</span>
                </button>
              </div>
              <p [id]="splitHintId()" class="tools-hint">Click in the narration where this scene should end, then split. The new scene keeps the same picture.</p>
            </div>
          }
          @if (!lineOnly()) {
            <p class="kw">Search words: {{ scene().keywords.join(', ') }}</p>
          }
        </div>
      </div>
    </article>
  `,
})
export class StorySceneCardComponent {
  readonly index = input.required<number>();
  readonly scene = input.required<PlanScene>();
  /** The narration as it is now, with any unsaved typing. */
  readonly narration = input.required<string>();
  readonly media = input.required<SceneMediaView>();
  /** ISO 639-1 code, so screen readers use the right voice. */
  readonly language = input<string>('');
  /** True while a save is in flight. */
  readonly disabled = input<boolean>(false);
  /** True when this scene has a change that is not saved. */
  readonly edited = input<boolean>(false);

  /** Whether to offer the voice at all: the API has previews switched on (#326). */
  readonly voiceAvailable = input<boolean>(false);
  /** What this scene's voice is doing. */
  readonly voice = input<VoiceView>(IDLE_VOICE);
  /** A short line under the button, such as how many new takes are left today. */
  readonly voiceNote = input<string>('');
  /** Which order and split controls are usable for this scene; null hides them. */
  readonly tools = input<SceneTools | null>(null);
  /** The length is not known until the scene is saved, because a split or merge changed its words. */
  readonly lengthPending = input<boolean>(false);
  /**
   * A line of a post, a dialogue or a chat (#332): it has words but no picture
   * of its own (one background plays behind every line), so the picture and its
   * buttons are not shown. unit names it ("Line", "Message", "Part"), and
   * speaker is who says it, if anyone.
   */
  readonly lineOnly = input<boolean>(false);
  readonly unit = input<string>('Scene');
  readonly speaker = input<string>('');
  readonly narrationChange = output<string>();
  /** Move one place up (-1) or down (1). */
  readonly move = output<-1 | 1>();
  /** Split at this character of the narration. */
  readonly split = output<number>();
  readonly merge = output<void>();
  /** The person pressed the voice button: play, or stop when it is playing. */
  readonly hear = output<void>();
  readonly choose = output<void>();
  readonly remove = output<void>();

  protected readonly maxChars = MAX_NARRATION_CHARS;
  protected readonly titleId = computed(() => `scene-${this.index() + 1}-title`);
  protected readonly textareaId = computed(() => `scene-${this.index() + 1}-narration`);
  protected readonly countId = computed(() => `scene-${this.index() + 1}-count`);
  protected readonly splitHintId = computed(() => `scene-${this.index() + 1}-split-hint`);
  protected toolId(kind: 'up' | 'down'): string {
    return `scene-${this.index() + 1}-move-${kind}`;
  }
  protected readonly chooseId = computed(() => `scene-${this.index() + 1}-choose`);
  protected readonly chars = computed(() => charCount(this.narration()));
  /** An empty scene has nothing to say. */
  protected readonly canHear = computed(() => this.narration().trim().length > 0);
  protected readonly problem = computed(() => {
    const v = this.voice();
    return v.kind === 'problem' ? v : null;
  });
  /** Said by screen readers when the state changes; the button label alone does not announce itself. */
  protected readonly voiceStatus = computed(() => {
    const n = this.index() + 1;
    switch (this.voice().kind) {
      case 'loading':
        return `Making the voice for scene ${n}.`;
      case 'playing':
        return `Playing scene ${n}.`;
      default:
        return '';
    }
  });
  protected readonly asset = computed(() => {
    const m = this.media();
    return m.state === 'asset' ? m.asset : null;
  });
  /** The plan chose this picture and the user has not changed it (#302, #303). */
  protected readonly picked = computed(() => {
    const m = this.media();
    return m.state === 'asset' && m.auto;
  });
  protected readonly providerName = computed(() => {
    const m = this.media();
    return m.state === 'unavailable' ? PROVIDER_NAMES[m.ref.provider] : '';
  });

  protected onInput(event: Event): void {
    this.narrationChange.emit((event.target as HTMLTextAreaElement).value);
  }
}
