import { DOCUMENT, DecimalPipe } from '@angular/common';
import { HttpErrorResponse } from '@angular/common/http';
import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  OnDestroy,
  OnInit,
  computed,
  inject,
  signal,
  viewChild,
} from '@angular/core';
import { Router } from '@angular/router';
import { LucideDynamicIcon } from '@lucide/angular';
import { Subscription } from 'rxjs';
import { NavbarComponent } from '../../shared/components/navbar/navbar.component';
import { ROBOTS_NOINDEX, setPageSeo, setRobots } from '../../shared/seo';
import { StoryPlanProblem, describeProblem } from './story-plan-problem';
import { DEFAULT_STORY_PLAN_LIMITS, StoryFormat, StoryPlanLimits, charCount } from './story-plan.models';
import { FORMAT_OPTIONS, formatOption, hasSpeakers, isVerbatim, parseConversation } from './story-formats';
import { StoryFormatPreviewComponent } from './story-format-preview.component';
import { StoryPlanService } from './story-plan.service';
import { StoryProblemComponent } from './story-problem.component';
import { EmailConfirmBannerComponent } from '../../shared/components/email-confirm-banner/email-confirm-banner.component';
import { isEmailNotVerified } from '../../shared/email-gate';

/**
 * Story2Shorts, step one: paste a story, get a plan. The planner is slow
 * (5 to 10 seconds, up to 25), so the page says so while it waits and never
 * clears the story: a failed attempt must not cost the user their text.
 */
@Component({
  selector: 'app-story-plan-page',
  standalone: true,
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [DecimalPipe, LucideDynamicIcon, NavbarComponent, StoryProblemComponent, StoryFormatPreviewComponent, EmailConfirmBannerComponent],
  styles: [`
    :host { display: block; }
    .narrow { width: min(48rem, 100%); }
    .narrow.with-preview { width: min(68rem, 100%); }
    .layout { display: grid; gap: var(--space-lg); grid-template-columns: minmax(0, 1fr); align-items: start; }
    @media (min-width: 64rem) { .with-preview .layout { grid-template-columns: minmax(0, 1fr) 270px; } }
    fieldset { margin: 0; padding: 0; border: 0; min-width: 0; }
    legend { padding: 0; font-weight: 600; }
    .formats { margin-top: var(--space-xs); display: grid; gap: var(--space-xs); grid-template-columns: repeat(auto-fit, minmax(13rem, 1fr)); }
    .fmt { display: flex; gap: var(--space-sm); align-items: flex-start; padding: var(--space-sm); border: 1px solid var(--color-rule); border-radius: var(--radius-control); background: var(--app-card); cursor: pointer; transition: border-color var(--dur-short) var(--ease-out); }
    .fmt:hover { border-color: var(--color-ink-2); }
    .fmt:has(input:checked) { border-color: var(--color-accent); box-shadow: inset 0 0 0 1px var(--color-accent); }
    .fmt:has(input:focus-visible) { outline: 2px solid var(--color-focus); outline-offset: 2px; }
    .fmt input { margin: 3px 0 0; width: 1.125rem; height: 1.125rem; flex: none; accent-color: var(--color-accent); }
    .fmt input:focus-visible { outline: none; }
    .fmt-name { display: block; font-weight: 600; }
    .fmt-blurb { display: block; margin-top: var(--space-3xs); font-size: var(--type-sm); color: var(--color-ink-2); }
    .title-field { margin-top: var(--space-xs); }
    @media (prefers-reduced-motion: reduce) { .fmt { transition: none; } }
    form { display: flex; flex-direction: column; gap: var(--space-md); }
    label { display: block; font-weight: 600; }
    .hint { margin: var(--space-3xs) 0 0; font-size: var(--type-sm); color: var(--color-ink-2); }
    textarea { margin-top: var(--space-xs); min-height: 14rem; resize: vertical; line-height: 1.6; }
    .under { margin-top: var(--space-xs); display: flex; flex-wrap: wrap; align-items: flex-start; justify-content: space-between; gap: var(--space-2xs) var(--space-lg); font-size: var(--type-sm); }
    .count { margin: 0; color: var(--color-ink-2); }
    .err { margin: 0; display: flex; align-items: flex-start; gap: var(--space-xs); font-weight: 500; color: var(--color-negative); }
    .go { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-md); }
    .wait { margin: 0; max-width: 28rem; font-size: var(--type-sm); color: var(--color-ink-2); }
    @media (max-width: 39.99rem) { .go .ui-btn { width: 100%; } }
    .fine { margin: 0; max-width: 42rem; font-size: var(--type-sm); color: var(--color-ink-2); }
  `],
  template: `
    <div class="ui-app">
      <app-navbar></app-navbar>
      <main id="main" class="ui-app-main narrow hm" [class.with-preview]="verbatim()">
        <app-email-confirm-banner />
        <div>
          <h1 class="ui-h1">Turn a story into a video plan</h1>
          <p class="ui-lead" data-testid="lead">
            @if (verbatim()) {
              Your words are read as you wrote them, up to {{ limits().maxLines }} {{ verbatimUnit() }} and
              {{ limits().maxTotalSeconds }} seconds in all, over one background you choose.
            } @else {
              Paste a story. It is split into {{ limits().minScenes }} to {{ limits().maxScenes }} scenes, up to
              {{ limits().maxTotalSeconds }} seconds in all, with narration for each. Then you choose a picture for every scene.
            }
          </p>
        </div>

        @if (!limits().enabled) {
          <app-story-problem [problem]="offProblem" />
        } @else {
          <div class="layout">
          <form class="ui-card" (submit)="onSubmit($event)" novalidate>
            @if (offered().length > 1) {
              <fieldset data-testid="formats">
                <legend>Kind of video</legend>
                <div class="formats">
                  @for (f of offered(); track f.value) {
                    <label class="fmt">
                      <input type="radio" name="format" [value]="f.value" [checked]="format() === f.value" [disabled]="planning()" (change)="setFormat(f.value)" />
                      <span>
                        <span class="fmt-name">{{ f.label }}</span>
                        <span class="fmt-blurb">{{ f.blurb }}</span>
                      </span>
                    </label>
                  }
                </div>
              </fieldset>
            }

            @if (format() === 'reddit') {
              <div>
                <label for="post-title">Title</label>
                <input
                  #titleField
                  id="post-title"
                  type="text"
                  class="ui-field title-field"
                  maxlength="300"
                  [value]="title()"
                  (input)="onTitle($event)"
                  [readOnly]="planning()"
                  [attr.aria-invalid]="titleError() ? 'true' : null"
                  [attr.aria-describedby]="titleError() ? 'title-error' : null"
                  placeholder="My neighbour keeps leaving notes on my car"
                />
                @if (titleError()) {
                  <p id="title-error" role="alert" class="err" style="margin-top: var(--space-xs)">
                    <svg lucideIcon="triangle-alert" [size]="16" aria-hidden="true" style="flex: none; margin-top: 2px"></svg>
                    {{ titleError() }}
                  </p>
                }
              </div>
            }

            <div>
              <label for="story">{{ option().textLabel }}</label>
              <p id="story-hint" class="hint">{{ option().textHint }}</p>
              <textarea
                #field
                id="story"
                rows="10"
                [value]="story()"
                (input)="onInput($event)"
                [readOnly]="planning()"
                [attr.aria-describedby]="describedBy()"
                [attr.aria-invalid]="fieldError() ? 'true' : null"
                [attr.placeholder]="option().placeholder || null"
                class="ui-field"
              ></textarea>
              <div class="under">
                <p id="story-count" class="count">
                  {{ chars() | number }} of {{ limits().maxStoryChars | number }} characters
                  @if (shortBy() > 0 && chars() > 0) {
                    · {{ shortBy() | number }} more needed
                  }
                </p>
                @if (fieldError()) {
                  <p id="story-error" role="alert" class="err">
                    <svg lucideIcon="triangle-alert" [size]="16" aria-hidden="true" style="flex: none; margin-top: 2px"></svg>
                    {{ fieldError() }}
                  </p>
                }
              </div>
            </div>

            <div class="go">
              <button type="submit" [disabled]="planning()" [attr.aria-busy]="planning()" class="ui-btn ui-btn--primary">
                @if (planning()) {
                  <svg lucideIcon="loader-2" [size]="16" aria-hidden="true" class="ui-spin"></svg>
                  Planning…
                } @else {
                  Plan my video
                }
              </button>
              <p role="status" class="wait" data-testid="progress">
                @if (planning()) {
                  Planning your video. This usually takes 5 to 10 seconds and can take up to 25. Keep this page open.
                }
              </p>
            </div>

            @if (problem(); as p) {
              <app-story-problem [problem]="p" />
            }

            <p class="fine">
              @if (verbatim()) {
                Your text is sent to an AI model that checks it against the content rules and suggests a background. The plan
                keeps your words, because they are what the video says. You can make {{ limits().perHour }} plans an hour.
              } @else {
                Your story is sent to an AI model to plan the scenes. We keep the plan, not the story. You can make
                {{ limits().perHour }} plans an hour.
              }
            </p>
          </form>
          @if (verbatim()) {
            <app-story-format-preview
              [format]="format()"
              [title]="title().trim()"
              [speakers]="conversation().speakers"
              [lines]="conversation().lines"
            />
          }
          </div>
        }
      </main>
    </div>
  `,
})
export class StoryPlanPageComponent implements OnInit, OnDestroy {
  private readonly service = inject(StoryPlanService);
  private readonly router = inject(Router);
  private readonly document = inject(DOCUMENT);
  private readonly field = viewChild<ElementRef<HTMLTextAreaElement>>('field');
  private readonly titleField = viewChild<ElementRef<HTMLInputElement>>('titleField');

  protected readonly limits = signal<StoryPlanLimits>(DEFAULT_STORY_PLAN_LIMITS);
  protected readonly story = signal('');
  protected readonly planning = signal(false);
  protected readonly problem = signal<StoryPlanProblem | null>(null);
  protected readonly fieldError = signal('');
  protected readonly titleError = signal('');
  protected readonly format = signal<StoryFormat>('story');
  protected readonly title = signal('');

  /** The formats the API offers now, in the page's order. */
  protected readonly offered = computed(() => {
    const on = this.limits().formats ?? ['story'];
    return FORMAT_OPTIONS.filter((f) => on.includes(f.value));
  });
  protected readonly option = computed(() => formatOption(this.format()));
  protected readonly verbatim = computed(() => isVerbatim(this.format()));
  protected readonly verbatimUnit = computed(() => (this.format() === 'chat' ? 'messages' : this.format() === 'reddit' ? 'parts' : 'lines'));
  /** The dialogue or chat as the preview reads it. A post's body is one line. */
  protected readonly conversation = computed(() => {
    if (hasSpeakers(this.format())) return parseConversation(this.story());
    return { speakers: [] as string[], lines: [] };
  });

  protected readonly chars = computed(() => charCount(this.story().trim()));
  protected readonly shortBy = computed(() => this.limits().minStoryChars - this.chars());
  protected readonly describedBy = computed(() =>
    ['story-hint', 'story-count', this.fieldError() ? 'story-error' : ''].filter(Boolean).join(' '),
  );

  /** What the page says when the planner is switched off on this site. */
  protected readonly offProblem = describeProblem(
    new HttpErrorResponse({ status: 503, error: { code: 'UNAVAILABLE' } }),
    'create',
  );

  private subs: Subscription[] = [];
  /** The refusal that says the email is not confirmed; set once, it stops further requests. */
  private emailHeld: unknown = null;

  ngOnInit(): void {
    setPageSeo(this.document, {
      title: 'Plan a video from a story | Indifferent',
      description: 'Paste a story and get a scene-by-scene plan for a short video, then choose a picture for each scene.',
      canonical: 'https://indifferent.fun/story/',
    });
    setRobots(this.document, ROBOTS_NOINDEX);

    // The limits come from the API so the counter and the checks never drift from
    // what the backend enforces. If the request fails the defaults still apply.
    this.subs.push(
      this.service.getLimits().subscribe({
        next: (l) => {
          if (l && l.maxStoryChars > 0 && l.minStoryChars > 0) {
            this.limits.set({ ...DEFAULT_STORY_PLAN_LIMITS, ...l });
          }
        },
        error: () => undefined,
      }),
    );
  }

  ngOnDestroy(): void {
    this.subs.forEach((s) => s.unsubscribe());
  }

  protected setFormat(format: StoryFormat): void {
    this.format.set(format);
    this.fieldError.set('');
    this.titleError.set('');
    this.problem.set(null);
  }

  protected onTitle(event: Event): void {
    this.title.set((event.target as HTMLInputElement).value);
    if (this.titleError()) this.titleError.set('');
  }

  protected onInput(event: Event): void {
    this.story.set((event.target as HTMLTextAreaElement).value);
    if (this.fieldError()) this.fieldError.set('');
  }

  protected onSubmit(event: Event): void {
    event.preventDefault();
    if (this.planning()) return;
    // The account must confirm its email first; asking again would only be refused again (#403).
    if (this.emailHeld) {
      this.problem.set(describeProblem(this.emailHeld, 'create'));
      return;
    }

    const { minStoryChars: min, maxStoryChars: max } = this.limits();
    const n = this.chars();
    if (n < min) {
      this.fieldError.set(`Add at least ${min} characters. Your story has ${n}.`);
      this.field()?.nativeElement.focus();
      return;
    }
    if (n > max) {
      this.fieldError.set(`The limit is ${max.toLocaleString('en-US')} characters. Yours has ${n.toLocaleString('en-US')}; shorten it by ${(n - max).toLocaleString('en-US')}.`);
      this.field()?.nativeElement.focus();
      return;
    }

    const format = this.format();
    if (format === 'reddit' && !this.title().trim()) {
      this.titleError.set('Add a title for the post.');
      this.titleField()?.nativeElement.focus();
      return;
    }
    if (hasSpeakers(format) && this.conversation().speakers.length < 2) {
      this.fieldError.set('Write each line as "Name: words", with two different names.');
      this.field()?.nativeElement.focus();
      return;
    }

    this.fieldError.set('');
    this.titleError.set('');
    this.problem.set(null);
    this.planning.set(true);
    this.subs.push(
      this.service.create(this.story().trim(), format, this.title().trim()).subscribe({
        next: (rec) => {
          this.planning.set(false);
          void this.router.navigate(['/story', rec.planId]);
        },
        error: (err) => {
          // The story stays in the box.
          this.planning.set(false);
          if (isEmailNotVerified(err)) this.emailHeld = err;
          this.problem.set(describeProblem(err, 'create'));
        },
      }),
    );
  }
}
