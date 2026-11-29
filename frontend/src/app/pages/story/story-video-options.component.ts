import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { CaptionStudioComponent } from '../../shared/components/caption-studio/caption-studio.component';
import { CaptionStyleValue } from '../../shared/caption-style';
import { languageName, voiceNote } from './story-video.models';
/** What the person chose: the voice, and the whole caption style. */
export interface VideoOptions {
  voice: string;
  caption: CaptionStyleValue;
  /** A dialogue's or a chat's two voices, in speaker order (#332). */
  voices?: string[];
}

/**
 * The two choices that shape a video: who reads it, and how the captions look.
 *
 * A story in Hindi has one voice, so that is stated instead of offered: a menu
 * with a single entry is a choice that is not one. Both groups are native form
 * controls (a select, and radio buttons in a fieldset), so the keyboard and
 * screen readers work as they do everywhere else. The voice is heard on the
 * scene cards ("Hear this scene", #326), not here; there is no sample of a
 * caption look to show.
 */
@Component({
  selector: 'app-story-video-options',
  standalone: true,
  imports: [CaptionStudioComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [`
    :host { display: block; }
    .grid { display: grid; gap: var(--space-lg); }
    @media (min-width: 48rem) { .grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } .wide { grid-column: 1 / -1; } }
    .lbl, legend { padding: 0; font-weight: 600; }
    .hint { margin: var(--space-3xs) 0 0; font-size: var(--type-sm); color: var(--color-ink-2); }
    select { margin-top: var(--space-xs); }
    .fixed { margin: var(--space-3xs) 0 0; }
    fieldset { margin: 0; padding: 0; border: 0; min-width: 0; }
    .opts { margin-top: var(--space-xs); display: flex; flex-direction: column; gap: var(--space-xs); }
    .opt { display: flex; align-items: flex-start; gap: var(--space-sm); min-height: 44px; padding: var(--space-xs) var(--space-sm); border: 1px solid var(--color-muted); border-radius: var(--radius-control); cursor: pointer; transition: border-color var(--dur-short) var(--ease-out); }
    .opt:hover { border-color: var(--color-ink-2); }
    .opt:has(input:checked) { border-color: var(--color-accent); box-shadow: inset 0 0 0 1px var(--color-accent); }
    .opt:has(input:focus-visible) { outline: 2px solid var(--color-focus); outline-offset: 2px; }
    .opt:has(input:disabled) { cursor: not-allowed; opacity: 0.6; }
    .opt input { margin: 3px 0 0; width: 1.125rem; height: 1.125rem; flex: none; accent-color: var(--color-accent); }
    .opt input:focus-visible { outline: none; }
    .name { display: block; font-weight: 600; }
    .blurb { display: block; font-size: var(--type-sm); color: var(--color-ink-2); }
    @media (prefers-reduced-motion: reduce) { .opt { transition: none; } }
  `],
  template: `
    <div class="grid">
      <div>
        @if (speakers().length === 2 && voices().length > 1) {
          @for (name of speakers(); track $index; let i = $index) {
            <label [for]="'video-voice-' + (i + 1)" class="lbl" [style.margin-top]="i ? 'var(--space-sm)' : null">Voice for {{ name }}</label>
            <select
              [id]="'video-voice-' + (i + 1)"
              [disabled]="disabled()"
              (change)="setSpeakerVoice(i, $event)"
              class="ui-field"
              [attr.data-testid]="'speaker-voice-' + (i + 1)"
            >
              @for (v of voices(); track v) {
                <option [value]="v" [selected]="v === speakerVoice(i)">{{ v }}</option>
              }
            </select>
          }
          @if (speakerVoice(0) === speakerVoice(1)) {
            <p class="hint" data-testid="same-voice">Both speakers have the same voice. Choose two different ones so they can be told apart.</p>
          }
        } @else if (voices().length > 1) {
          <label for="video-voice" class="lbl">Voice</label>
          <p id="video-voice-hint" class="hint">
            Who reads the {{ language() === 'en' ? '' : languageName(language()) + ' ' }}narration.
          </p>
          <select
            id="video-voice"
            [value]="value().voice"
            [disabled]="disabled()"
            (change)="setVoice($event)"
            aria-describedby="video-voice-hint video-voice-note"
            class="ui-field"
          >
            @for (v of voices(); track v) {
              <option [value]="v" [selected]="v === value().voice">{{ v }}</option>
            }
          </select>
          <p id="video-voice-note" class="hint" data-testid="voice-note">{{ note() }}</p>
        } @else {
          <p class="lbl" style="margin: 0">Voice</p>
          <p class="fixed" data-testid="voice-fixed">{{ value().voice }}</p>
          <p class="hint" data-testid="voice-note">{{ languageName(language()) }} narration has one voice, so there is nothing to choose.</p>
        }
      </div>

      @if (captions()) {
        <div class="wide">
          <p class="lbl" style="margin: 0">Captions</p>
          <p id="video-caption-hint" class="hint">Burned into the video, in time with the narration.</p>
          <app-caption-studio
            idPrefix="video-cap"
            [value]="value().caption"
            [disabled]="disabled()"
            [language]="language()"
            (valueChange)="setCaption($event)"
          />
        </div>
      } @else {
        <p class="hint wide" data-testid="no-captions">A chat story has no captions: the messages are on screen as bubbles.</p>
      }
    </div>
  `,
})
export class StoryVideoOptionsComponent {
  /** The plan's language code. It decides which voices can read the story. */
  readonly language = input.required<string>();
  /** The voices for that language, default first. */
  readonly voices = input.required<string[]>();
  readonly value = input.required<VideoOptions>();
  readonly disabled = input(false);
  /** A dialogue's or a chat's speaker names; each gets a voice of their own. */
  readonly speakers = input<string[]>([]);
  /** False for a chat story, which shows its words in bubbles instead. */
  readonly captions = input(true);
  readonly valueChange = output<VideoOptions>();

  protected readonly languageName = languageName;
  protected readonly note = computed(() => voiceNote(this.value().voice, this.language()));

  protected setVoice(event: Event): void {
    this.valueChange.emit({ ...this.value(), voice: (event.target as HTMLSelectElement).value });
  }

  protected speakerVoice(i: number): string {
    return this.value().voices?.[i] ?? this.voices()[i] ?? this.voices()[0] ?? '';
  }

  protected setSpeakerVoice(i: number, event: Event): void {
    const voices = [this.speakerVoice(0), this.speakerVoice(1)];
    voices[i] = (event.target as HTMLSelectElement).value;
    this.valueChange.emit({ ...this.value(), voice: voices[0], voices });
  }

  protected setCaption(caption: CaptionStyleValue): void {
    this.valueChange.emit({ ...this.value(), caption });
  }
}
