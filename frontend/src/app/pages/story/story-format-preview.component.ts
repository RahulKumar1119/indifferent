import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { StoryFormat } from './story-plan.models';
import { PreviewLine } from './story-formats';

/**
 * A still of how a post, a dialogue or a chat will look (#332), drawn in the
 * page at a quarter of the video's 1080x1920 size. Its colours and layout are
 * the video's, as the renderer draws them (backend/internal/storyvideo/
 * overlay.go), not the site's: it is a picture of the output. It is a sketch,
 * so it says so; the real frame is drawn when the video is made.
 */
@Component({
  selector: 'app-story-format-preview',
  standalone: true,
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [`
    :host { display: block; }
    figure { margin: 0; }
    .frame { position: relative; width: 270px; max-width: 100%; aspect-ratio: 9 / 16; overflow: hidden; border-radius: var(--radius-control); border: 1px solid var(--color-rule); background: #404040; font-family: 'Go', 'Outfit', system-ui, sans-serif; }
    .bg { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; filter: brightness(0.92); }
    figcaption { margin-top: var(--space-xs); max-width: 270px; font-size: var(--type-xs); color: var(--color-ink-2); }

    .card { position: absolute; left: 17.5px; right: 17.5px; top: 38%; transform: translateY(-50%); padding: 11px; border-radius: 7px; background: #fff; color: #141414; }
    .who { display: flex; align-items: center; gap: 5px; }
    .avatar { width: 17px; height: 17px; border-radius: 50%; background: #b9b9be; flex: none; }
    .name { margin: 0; font-size: 9px; font-weight: 700; line-height: 1.1; }
    .meta { margin: 0; font-size: 7.5px; color: #6b6b6b; }
    .title { margin: 7px 0 0; font-size: 14.5px; font-weight: 700; line-height: 1.05; overflow-wrap: anywhere; }

    .tag { position: absolute; left: 50%; transform: translateX(-50%); top: 375px; padding: 0 7.5px; height: 19px; display: flex; align-items: center; border-radius: 10px; font-size: 10px; font-weight: 700; color: #141414; white-space: nowrap; }
    .cap { position: absolute; left: 12px; right: 12px; bottom: 75px; text-align: center; }
    .cap span { display: inline; padding: 1px 3px; background: #000; color: #fff; font-size: 17px; line-height: 1.35; box-decoration-break: clone; -webkit-box-decoration-break: clone; }

    .head { position: absolute; left: 15px; right: 15px; top: 37.5px; height: 30px; display: flex; align-items: center; gap: 6px; padding: 0 7.5px; border-radius: 8.5px; background: rgb(255 255 255 / 0.92); color: #141414; font-size: 10.5px; font-weight: 700; }
    .head .avatar { width: 19px; height: 19px; display: grid; place-items: center; color: #fff; font-size: 9.5px; }
    .msgs { position: absolute; left: 15px; right: 15px; bottom: 90px; display: flex; flex-direction: column; gap: 4px; }
    .b { max-width: 180px; padding: 5px 7.5px; border-radius: 8.5px; font-size: 11.5px; line-height: 1.2; overflow-wrap: anywhere; }
    .b.l { align-self: flex-start; background: #e9e9eb; color: #141414; }
    .b.r { align-self: flex-end; background: #2f6fed; color: #fff; }
    .typing { display: flex; gap: 3px; padding: 8px 10px; }
    .typing i { width: 4.5px; height: 4.5px; border-radius: 50%; background: #8e8e93; }
    .b.r.typing i { background: rgb(255 255 255 / 0.75); }
    .empty { position: absolute; inset: 0; display: grid; place-items: center; padding: 20px; text-align: center; color: #d0d0d0; font-size: 12px; }
  `],
  template: `
    <figure [attr.aria-label]="label()">
      <div class="frame" aria-hidden="true" data-testid="format-preview">
        @if (backgroundUrl()) {
          <img class="bg" [src]="backgroundUrl()" alt="" />
        }
        @switch (format()) {
          @case ('reddit') {
            <div class="card" data-testid="preview-card">
              <div class="who">
                <span class="avatar"></span>
                <div>
                  <p class="name">Anonymous</p>
                  <p class="meta">Story</p>
                </div>
              </div>
              <p class="title" [attr.lang]="language() || null">{{ title() || 'Your title appears here' }}</p>
            </div>
          }
          @case ('dialogue') {
            @if (first(); as l) {
              <span class="tag" data-testid="preview-tag" [style.background]="l.speaker === 2 ? '#4fc3f7' : '#ffb020'">{{ nameOf(l.speaker) }}</span>
              <p class="cap"><span>{{ l.text }}</span></p>
            } @else {
              <p class="empty">Write a line like "Sam: Are you awake?" to see it here.</p>
            }
          }
          @case ('chat') {
            <div class="head">
              <span class="avatar">{{ initial() }}</span>
              {{ speakers()[0] || 'Them' }}
            </div>
            @if (shown().length) {
              <div class="msgs" data-testid="preview-messages">
                @for (l of shown(); track $index) {
                  <p class="b" [class.l]="l.speaker !== 2" [class.r]="l.speaker === 2">{{ l.text }}</p>
                }
                <p class="b typing" [class.l]="nextSpeaker() !== 2" [class.r]="nextSpeaker() === 2"><i></i><i></i><i></i></p>
              </div>
            } @else {
              <p class="empty">Write a message like "Mum: Where are you?" to see it here.</p>
            }
          }
        }
      </div>
      <figcaption>A sketch of how the video looks. The real frames are drawn when it is made.</figcaption>
    </figure>
  `,
})
export class StoryFormatPreviewComponent {
  readonly format = input.required<StoryFormat>();
  readonly title = input('');
  readonly speakers = input<string[]>([]);
  readonly lines = input<PreviewLine[]>([]);
  /** A still of the chosen background, or empty for the plain grey frame. */
  readonly backgroundUrl = input('');
  readonly language = input('');

  protected readonly first = computed(() => this.lines()[0] ?? null);
  /** A chat shows the first few messages, then the next sender typing. */
  protected readonly shown = computed(() => this.lines().slice(0, 3));
  protected readonly nextSpeaker = computed(() => this.lines()[3]?.speaker ?? (this.shown().at(-1)?.speaker === 2 ? 1 : 2));
  protected readonly initial = computed(() => (Array.from(this.speakers()[0] ?? 'T')[0] ?? 'T').toUpperCase());
  protected readonly label = computed(() => {
    switch (this.format()) {
      case 'reddit':
        return 'Preview: the title on a plain card over the background';
      case 'dialogue':
        return "Preview: the speaker's name above the captions";
      case 'chat':
        return 'Preview: the messages as chat bubbles, with the next one being typed';
    }
    return 'Preview';
  });

  protected nameOf(speaker: number): string {
    return this.speakers()[speaker - 1] ?? '';
  }
}
