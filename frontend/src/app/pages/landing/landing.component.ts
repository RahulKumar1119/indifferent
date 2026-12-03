import { Component, OnInit, inject } from '@angular/core';
import { DOCUMENT } from '@angular/common';
import { RouterLink } from '@angular/router';
import { LucideDynamicIcon } from '@lucide/angular';
import { PRODUCT_FACTS } from '../../core/config/product-facts';
import { PublicHeaderComponent } from '../../shared/components/public-header/public-header.component';
import { RevealDirective } from '../../shared/directives/reveal.directive';
import { setJsonLd, setPageSeo } from '../../shared/seo';
import { DemoVideoComponent } from '../../shared/components/demo-video/demo-video.component';
import { FlipbookComponent } from './flipbook.component';
import { LandingClosingComponent } from './landing-closing.component';
import { LandingHeroComponent } from './landing-hero.component';

import { FREE_BETA_FAQ } from '../../core/config/free-beta';

const I = PRODUCT_FACTS.infographic;
const M = PRODUCT_FACTS.mergeVideo;

/**
 * The home page. Its layout follows a common pattern for creative tools: a centred
 * headline on one bold panel, a "what are you starting from" picker, the product video
 * right under it, then one row per tool, who it is for, and a closing call to action.
 * Colours, type and radii come from the tokens only (DESIGN.md). The two panels are
 * pinned to the dark set (hm-on-dark), as the old hero was.
 */
@Component({
  selector: 'app-landing',
  standalone: true,
  imports: [RouterLink, LucideDynamicIcon, PublicHeaderComponent, RevealDirective, FlipbookComponent, DemoVideoComponent, LandingClosingComponent, LandingHeroComponent],
  styles: [`
    :host { display: block; }
    .page { background: var(--color-paper); color: var(--color-ink); font-family: var(--font-body); font-size: var(--type-md); line-height: 1.55; -webkit-font-smoothing: antialiased; }
    .wrap { width: min(var(--container), 100%); margin-inline: auto; padding-inline: var(--gutter); }
    .serif { font-family: var(--font-display); font-weight: 500; letter-spacing: var(--tracking-display); line-height: 1.04; overflow-wrap: break-word; min-width: 0; text-wrap: balance; margin: 0; }
    h2.serif { font-size: var(--type-section); max-width: 22ch; }
    h3.serif { font-size: var(--type-title); line-height: 1.2; }
    .feature h3.serif { font-size: var(--type-display-s); line-height: 1.08; max-width: 18ch; }
    p { margin: 0; }
    .muted { color: var(--color-muted); }
    .body { color: var(--color-ink-2); max-width: 56ch; margin-top: var(--space-md); }
    .center { text-align: center; margin-inline: auto; }
    .center.body { margin-inline: auto; }

    .hero-actions { display: flex; flex-wrap: wrap; justify-content: center; gap: var(--space-md); margin-top: var(--space-xl); }

    /* The product video, framed, overlapping the bottom of the panel */
    .showcase { position: relative; margin-top: calc(-1 * (var(--space-4xl) + var(--space-lg))); }
    .frame { max-width: 64rem; margin-inline: auto; padding: var(--space-sm); background: var(--color-paper); border: 1px solid var(--color-rule); border-radius: var(--radius-surface); box-shadow: 0 32px 64px -32px color-mix(in oklab, var(--color-ink) 50%, transparent); }

    /* Facts, in figures, instead of a logo wall */
    .facts dl { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--space-lg); margin: 0; padding: var(--space-2xl) 0 var(--space-xl); text-align: center; }
    @media (min-width: 48rem) { .facts dl { grid-template-columns: repeat(4, minmax(0, 1fr)); } }
    .facts dt { font-size: var(--type-sm); color: var(--color-muted); }
    .facts dd { margin: var(--space-3xs) 0 0; font-family: var(--font-display); font-size: var(--type-2xl); font-weight: 500; font-variant-numeric: lining-nums tabular-nums; }

    .section { padding: var(--space-3xl) 0; }
    .section.tint { background: var(--color-paper-2); }
    .intro { text-align: center; }
    .intro h2.serif { margin-inline: auto; }
    .intro .body { margin-inline: auto; }

    /* One row per tool: text and a real screen, sides alternating */
    .feature { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-2xl); align-items: center; padding: var(--space-2xl) 0; }
    .feature + .feature { border-top: 1px solid var(--color-rule); }
    @media (min-width: 64rem) {
      .feature { grid-template-columns: minmax(0, 0.9fr) minmax(0, 1.1fr); }
      .feature.flip > :first-child { order: 2; }
      .feature.flip { grid-template-columns: minmax(0, 1.1fr) minmax(0, 0.9fr); }
    }
    .tag { display: inline-flex; align-items: center; gap: var(--space-xs); font-size: var(--type-sm); font-weight: 600; color: var(--color-accent-text); margin-bottom: var(--space-sm); }
    ul.ticks { list-style: none; margin: var(--space-lg) 0 0; padding: 0; display: grid; gap: var(--space-sm); color: var(--color-ink-2); }
    ul.ticks li { padding-left: var(--space-lg); position: relative; }
    ul.ticks li::before { content: ''; position: absolute; left: 0; top: 0.7em; width: 10px; height: 2px; background: var(--color-accent); }
    dl.spec { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--space-md); margin: var(--space-xl) 0 0; padding-top: var(--space-lg); border-top: 1px solid var(--color-rule); }
    dl.spec dt { font-size: var(--type-sm); color: var(--color-muted); }
    dl.spec dd { margin: var(--space-3xs) 0 0; font-weight: 600; }
    .row-actions { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-xs) var(--space-lg); margin-top: var(--space-xl); }
    figure.shot { margin: 0; }
    figure.shot img { display: block; width: 100%; height: auto; border: 1px solid var(--color-rule); border-radius: var(--radius-surface); background: var(--color-paper-2); }
    figure.shot figcaption { margin-top: var(--space-sm); font-size: var(--type-sm); color: var(--color-muted); max-width: 70ch; }
    .code { background: var(--color-paper-3); border: 1px solid var(--color-rule); border-radius: var(--radius-surface); padding: var(--space-lg); }
    .code pre { margin: 0; overflow-x: auto; font-size: var(--type-sm); line-height: 1.7; color: var(--color-ink); }

    .text-link { display: inline-flex; align-items: center; min-height: 44px; font-weight: 600; color: var(--color-accent-text); text-underline-offset: 0.2em; }
    .text-link:hover { color: var(--color-ink); }

    /* Cards: the browser tools and the audiences */
    .cards { list-style: none; margin: var(--space-2xl) 0 0; padding: 0; display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--gap-columns); }
    @media (min-width: 48rem) { .cards.three { grid-template-columns: repeat(3, minmax(0, 1fr)); } .cards.four { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
    @media (min-width: 72rem) { .cards.four { grid-template-columns: repeat(4, minmax(0, 1fr)); } }
    .card { display: flex; flex-direction: column; height: 100%; background: var(--color-paper); border: 1px solid var(--color-rule); border-radius: var(--radius-surface); overflow: hidden; }
    .tint .card { background: var(--color-paper); }
    .card img { display: block; width: 100%; height: auto; aspect-ratio: 16 / 10; object-fit: cover; border-bottom: 1px solid var(--color-rule); background: var(--color-paper-3); }
    .card-body { display: flex; flex-direction: column; flex: 1; padding: var(--space-lg); }
    .card h3 { margin: 0; font-size: var(--type-lg); font-weight: 600; line-height: 1.25; }
    .card .ticks { margin-top: var(--space-md); gap: var(--space-xs); font-size: var(--type-sm); }
    .card dl.spec { margin-top: var(--space-lg); }
    .card .card-foot { margin-top: auto; padding-top: var(--space-lg); }
    .who-icon { display: grid; place-items: center; width: 44px; height: 44px; border-radius: var(--radius-control); background: var(--color-paper-3); color: var(--color-accent-text); margin-bottom: var(--space-md); }
    .card .card-text { margin-top: var(--space-xs); color: var(--color-ink-2); font-size: var(--type-sm); }

    ol.steps { list-style: none; margin: var(--space-xl) 0 0; padding: 0; }
    ol.steps > li { display: grid; grid-template-columns: 56px minmax(0, 1fr); gap: var(--space-lg); padding: var(--space-lg) 0; border-top: 1px solid var(--color-rule); }
    ol.steps > li:last-child { border-bottom: 1px solid var(--color-rule); }
    .step-n { font-family: var(--font-display); font-size: var(--type-2xl); color: var(--color-accent-text); line-height: 1; font-variant-numeric: lining-nums tabular-nums; }
    .step-title { margin: 0; font-size: var(--type-lg); font-weight: 600; }
    .split { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-2xl); align-items: start; }
    @media (min-width: 64rem) { .split { grid-template-columns: minmax(0, 0.9fr) minmax(0, 1.1fr); } }

    .faq-list { display: grid; gap: var(--space-sm); margin-top: var(--space-xl); }
    details.faq { background: var(--color-paper); border: 1px solid var(--color-rule); border-radius: var(--radius-surface); padding: 0 var(--space-lg); }
    details.faq summary { display: flex; align-items: center; justify-content: space-between; gap: var(--space-md); min-height: 56px; cursor: pointer; list-style: none; font-weight: 600; }
    details.faq summary::-webkit-details-marker { display: none; }
    details.faq summary:focus-visible { outline: 2px solid var(--color-focus); outline-offset: 2px; border-radius: var(--radius-control); }
    details.faq .faq-chevron { flex-shrink: 0; color: var(--color-muted); transition: transform var(--dur-short) var(--ease-out); }
    details.faq[open] .faq-chevron { transform: rotate(180deg); }
    details.faq p { padding: 0 0 var(--space-lg); color: var(--color-ink-2); }
    details.faq p:has(+ .faq-more) { padding-bottom: var(--space-2xs); }

    /* Closing call to action: the dark panel again */
    .cta { padding: var(--space-3xl) var(--space-sm) 0; }
    .cta-panel { background: var(--color-paper); color: var(--color-ink); border-radius: var(--radius-surface); padding: var(--space-3xl) var(--gutter); text-align: center; }
    .cta-panel h2.serif { margin-inline: auto; }
    .cta-panel .body { color: var(--color-ink-2); margin-inline: auto; }

    .text-link:focus-visible { outline: 2px solid var(--color-focus); outline-offset: 2px; border-radius: 2px; }

    @media (max-width: 40rem) { .showcase { margin-top: calc(-1 * var(--space-4xl)); } }
    @media (prefers-reduced-motion: reduce) { details.faq .faq-chevron { transition: none; } }
  `],
  template: `
    <div class="page hm hm-on-light">
      <app-public-header />

      <app-landing-hero />

      <main>
        <!-- DEMO: framed under the hero, loaded only when played -->
        <section id="demo" class="showcase scroll-mt-24" aria-labelledby="demo-heading">
          <div class="wrap">
            <h2 id="demo-heading" class="sr-only">Watch the demo</h2>
            <div class="frame"><app-demo-video /></div>
          </div>
        </section>

        <!-- Facts: stated once, in figures -->
        <section class="facts" aria-label="The studio at a glance">
          <div class="wrap">
            <dl>
              <div><dt>Tools in one studio</dt><dd>7</dd></div>
              <div><dt>Story videos</dt><dd>Up to 90 seconds</dd></div>
              <div><dt>Shorts from</dt><dd>Up to 1 hour</dd></div>
              <div><dt>Price</dt><dd>Free during beta</dd></div>
            </dl>
          </div>
        </section>

        <!-- TOOLS: one row each -->
        <section class="section tint" aria-labelledby="tools-heading">
          <div class="wrap">
            <div class="intro reveal" appReveal>
              <h2 id="tools-heading" class="serif">One studio for every kind of video.</h2>
              <p class="body">Start from a story, a file of questions or a long recording. You check the plan, Indifferent does the editing.</p>
            </div>

            <!-- STORY: the flagship -->
            <article id="story" class="feature scroll-mt-24 reveal" appReveal aria-labelledby="story-heading">
              <div>
                <p class="tag"><svg lucideIcon="clapperboard" [size]="18" aria-hidden="true"></svg>Story to video</p>
                <h3 id="story-heading" class="serif">A written story, turned into a narrated video.</h3>
                <p class="body">
                  Paste a short story. A language model breaks it into scenes, writes the narration and searches for a
                  matching photo or clip for each one. You review every scene, swap any picture, then render the video.
                </p>
                <ul class="ticks">
                  <li>A story of 30 to 5000 characters, planned into 2 to 10 scenes</li>
                  <li>Stock photos and clips from Pexels and Pixabay, yours to swap</li>
                  <li>Narration by Amazon Polly in the story's own language</li>
                  <li>You confirm every scene and picture before anything renders</li>
                </ul>
                <dl class="spec">
                  <div><dt>Output</dt><dd>1080×1920 MP4</dd></div>
                  <div><dt>Length</dt><dd>Up to 90 seconds</dd></div>
                </dl>
                <div class="row-actions">
                  <a routerLink="/story" class="ui-btn ui-btn--secondary">Paste a story</a>
                  <a routerLink="/features/story-video" class="text-link">See how story to video works</a>
                </div>
              </div>
              <figure class="shot">
                <img
                  src="landing/story-editor.webp"
                  width="1280"
                  height="860"
                  loading="lazy"
                  decoding="async"
                  alt="The Story editor in Indifferent: a video plan with its opening line, the first of six scenes, a stock clip of two rowing boats, and the narration text ready to edit."
                />
                <figcaption>The Story editor, with a plan made from a short sample story. Each scene has a stock clip you can replace and narration you can edit.</figcaption>
              </figure>
            </article>

            <!-- QUIZ: the plain text file -->
            <article id="format" class="feature flip scroll-mt-24 reveal" appReveal aria-labelledby="format-heading">
              <div>
                <p class="tag"><svg lucideIcon="file-text" [size]="18" aria-hidden="true"></svg>Quiz videos</p>
                <h3 id="format-heading" class="serif">Quiz videos start as a plain text file.</h3>
                <p class="body">
                  No special editor, no spreadsheet, no formatting to clean up. Number the questions, list the options, and mark the answer.
                  Numbering, bulleted options and tab-indented answers are all detected. The answer can be marked on its own line,
                  or on the option itself with a trailing <span>*</span>.
                </p>
                <ul class="ticks">
                  <li>Up to 5 MB, plain text only</li>
                  <li>Multiple correct answers supported</li>
                  <li>One question per slide, with an answer reveal</li>
                </ul>
                <div class="row-actions">
                  <a routerLink="/projects/new" class="ui-btn ui-btn--secondary">Create a quiz video</a>
                  <a routerLink="/features/txt-to-video-quiz" class="text-link">See the quiz video feature</a>
                </div>
              </div>
              <div class="code">
                <pre><code>1. What is the capital of France?
A. London
B. Paris
C. Berlin
D. Madrid
Answer: B

2. Which planet is known as the Red Planet?
A. Venus
B. Jupiter
C. Mars
D. Saturn
Answer: C</code></pre>
              </div>
            </article>

            <!-- SHORTS -->
            <article id="shorts" class="feature scroll-mt-24 reveal" appReveal aria-labelledby="shorts-heading">
              <div>
                <p class="tag"><svg lucideIcon="scissors" [size]="18" aria-hidden="true"></svg>AI Shorts</p>
                <h3 id="shorts-heading" class="serif">A long video, cut into ranked vertical clips.</h3>
                <p class="body">
                  Drop in a podcast, an interview or a lecture. It is transcribed word by word, a language model picks
                  the strongest moments from the transcript, and the top ones are rendered as 9:16 clips with captions burned in.
                </p>
                <ul class="ticks">
                  <li>Video or audio in: MP4, MOV, MP3, WAV, 30 seconds to 1 hour</li>
                  <li>Up to 3 clips per upload, 30 to 90 seconds each, ranked by score</li>
                  <li>Face detection centers the 9:16 window on the speaker</li>
                  <li>Blur-fill keeps text cards and screen recordings whole</li>
                  <li>Burned-in captions, with an optional animated style</li>
                </ul>
                <dl class="spec">
                  <div><dt>Output</dt><dd>1080×1920 MP4</dd></div>
                  <div><dt>Codec</dt><dd>H.264 + AAC, 30fps</dd></div>
                </dl>
                <div class="row-actions">
                  <a routerLink="/shorts-maker" class="ui-btn ui-btn--secondary">Open the Shorts generator</a>
                  <a routerLink="/features/ai-shorts" class="text-link">How AI Shorts works</a>
                </div>
              </div>
              <figure class="shot">
                <img src="/screenshots/tools-shorts.webp" width="1280" height="800" loading="lazy" decoding="async" alt="The AI Shorts page, where you drop in a long video or audio file" />
              </figure>
            </article>
          </div>
        </section>

        <!-- BROWSER TOOLS -->
        <section id="browser-tools" class="section scroll-mt-24" aria-labelledby="browser-heading">
          <div class="wrap">
            <div class="intro reveal" appReveal>
              <h2 id="browser-heading" class="serif">Four tools that run in your browser.</h2>
              <p class="body">Free, with no account. Your files never leave your device.</p>
            </div>
            <ul class="cards four">
              <li>
                <article class="card">
                  <img src="/screenshots/tools-watermark.webp" width="1280" height="800" loading="lazy" decoding="async" alt="The watermark editor: a quiz slide with a text watermark in the preview, and the watermark settings beside it" />
                  <div class="card-body">
                    <h3>Watermark tool</h3>
                    <p class="card-text">Stamp a text or logo watermark, drag it where you want it, and export. There is no upload and no account.</p>
                    <ul class="ticks">
                      <li>Text in 10 typefaces, or your own logo image</li>
                      <li>Size, opacity, colour and rotation, all adjustable</li>
                      <li>Video out as MP4, rendered on your own machine</li>
                    </ul>
                    <dl class="spec">
                      <div><dt>Accepts</dt><dd>JPG, PNG, WebP, MP4, WebM, MOV</dd></div>
                      <div><dt>Uploads</dt><dd>Nothing, ever</dd></div>
                    </dl>
                    <div class="card-foot">
                      <a routerLink="/tools/add-watermark" class="ui-btn ui-btn--secondary">Open the watermark tool</a>
                      <a routerLink="/features/watermark" class="text-link" style="margin-left:var(--space-sm)">Details</a>
                    </div>
                  </div>
                </article>
              </li>
              <li>
                <article class="card">
                  <img src="/screenshots/tools-infographic.webp" width="1280" height="800" loading="lazy" decoding="async" alt="The infographic maker: a key points infographic in the preview, and the template, size and colour choices beside it" />
                  <div class="card-body">
                    <h3>Infographic maker</h3>
                    <p class="card-text">{{ infographic.templates }} templates, charts from your own numbers and icons you can drag.</p>
                    <ul class="ticks">
                      <li>Key points, steps, timelines, charts, flow charts and mind maps</li>
                      <li>{{ infographic.sizes.length }} sizes, from portrait to landscape</li>
                      <li>{{ infographic.exports.join(', ') }} download</li>
                    </ul>
                    <div class="card-foot">
                      <a routerLink="/tools/infographic-maker" class="ui-btn ui-btn--secondary">Open the infographic maker</a>
                      <a routerLink="/features/infographic-maker" class="text-link" style="margin-left:var(--space-sm)">Details</a>
                    </div>
                  </div>
                </article>
              </li>
              <li>
                <article class="card">
                  <img src="/screenshots/tools-merge-video.webp" width="1280" height="800" loading="lazy" decoding="async" alt="The merge video tool: three clips in order, the preview of the joined video, and the shape, fit, resolution and music settings" />
                  <div class="card-body">
                    <h3>Merge videos</h3>
                    <p class="card-text">Join videos and photos into one MP4, in any order, with music and a crossfade.</p>
                    <ul class="ticks">
                      <li>Up to {{ merge.maxFiles }} files, in any order</li>
                      <li>{{ merge.shapes.join(', ') }}</li>
                      <li>{{ merge.resolutions.join(' or ') }} MP4</li>
                    </ul>
                    <div class="card-foot">
                      <a routerLink="/tools/merge-video" class="ui-btn ui-btn--secondary">Open the merge tool</a>
                      <a routerLink="/features/merge-video" class="text-link" style="margin-left:var(--space-sm)">Details</a>
                    </div>
                  </div>
                </article>
              </li>
              <li>
                <article class="card">
                  <img src="/screenshots/tools-video-to-gif.webp" width="1280" height="800" loading="lazy" decoding="async" alt="The video to GIF tool: a video with its start and end times, and the width, frame rate and speed settings" />
                  <div class="card-body">
                    <h3>Video to GIF</h3>
                    <p class="card-text">Cut a few seconds from a video and turn them into an animated GIF.</p>
                    <ul class="ticks">
                      <li>Up to {{ gif.maxSeconds }} seconds and {{ gif.maxWidth }} pixels wide</li>
                      <li>{{ gif.fps[0] }} to {{ gif.fps[gif.fps.length - 1] }} frames per second</li>
                      <li>{{ gif.speeds[0] }} to {{ gif.speeds[gif.speeds.length - 1] }} speed</li>
                    </ul>
                    <div class="card-foot">
                      <a routerLink="/tools/video-to-gif" class="ui-btn ui-btn--secondary">Open the GIF maker</a>
                      <a routerLink="/features/video-to-gif" class="text-link" style="margin-left:var(--space-sm)">Details</a>
                    </div>
                  </div>
                </article>
              </li>
            </ul>
          </div>
        </section>

        <!-- WHO -->
        <section id="who" class="section tint scroll-mt-24" aria-labelledby="who-heading">
          <div class="wrap">
            <div class="intro reveal" appReveal>
              <h2 id="who-heading" class="serif">Made for people who start with words.</h2>
              <p class="body">No timeline to learn and no editing skills needed.</p>
            </div>
            <ul class="cards four">
              @for (u of useCases; track u.title) {
                <li>
                  <article class="card">
                    <div class="card-body">
                      <span class="who-icon"><svg [lucideIcon]="u.icon" [size]="22" aria-hidden="true"></svg></span>
                      <h3>{{ u.title }}</h3>
                      <p class="card-text">{{ u.text }}</p>
                      <div class="card-foot"><a [routerLink]="u.href" class="text-link">{{ u.cta }}</a></div>
                    </div>
                  </article>
                </li>
              }
            </ul>
          </div>
        </section>

        <!-- PROCESS -->
        <section id="process" class="section scroll-mt-24" aria-labelledby="process-heading">
          <div class="wrap split">
            <div class="reveal" appReveal style="order:2">
              <app-flipbook />
              <a routerLink="/blog/quiz-file-format-guide" class="text-link">Read the format guide</a>
            </div>
            <div class="reveal" appReveal>
              <h2 id="process-heading" class="serif">How a quiz video works.</h2>
              <p class="body">Three steps from a text file to a finished video.</p>
              <ol class="steps">
                @for (s of steps; track s.n) {
                  <li>
                    <span class="step-n">{{ s.n }}</span>
                    <div>
                      <h3 class="step-title">{{ s.title }}</h3>
                      <p class="body" style="margin-top:var(--space-2xs)">{{ s.body }}</p>
                    </div>
                  </li>
                }
              </ol>
            </div>
          </div>
        </section>
      </main>

      <!-- FAQ -->
      <section id="faq" class="section tint" aria-labelledby="faq-heading">
        <div class="wrap reveal" appReveal style="max-width:900px">
          <h2 id="faq-heading" class="serif">Before you upload.</h2>
          <div class="faq-list">
            @for (f of faqs; track f.q) {
              <details class="faq">
                <summary>
                  {{ f.q }}
                  <svg class="faq-chevron" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m6 9 6 6 6-6"/></svg>
                </summary>
                <p>{{ f.a }}</p>
                @if (f.link) {
                  <p class="faq-more"><a [routerLink]="f.link.path" class="text-link">{{ f.link.label }}</a></p>
                }
              </details>
            }
          </div>
        </div>
      </section>

      <!-- Closing call to action -->
      <section class="cta" aria-labelledby="cta-heading">
        <div class="cta-panel hm-on-dark">
          <h2 id="cta-heading" class="serif">Your next video starts with words you already have.</h2>
          <p class="body">Paste a story and get a plan of scenes in about a minute. It is free during beta.</p>
          <div class="hero-actions">
            <a routerLink="/story" class="ui-btn ui-btn--primary">Create my first video</a>
            <a routerLink="/tools" class="ui-btn ui-btn--secondary">See all tools</a>
          </div>
        </div>
      </section>

      <app-landing-closing />
    </div>
  `,
})
export class LandingComponent implements OnInit {
  private readonly document = inject(DOCUMENT);

  faqs: { q: string; a: string; link?: { label: string; path: string } }[] = [
    { q: 'What file do I need?', a: 'A plain text (.txt) file containing your multiple-choice questions. Number each question, list the options, and mark the answer. Numbered, bulleted and tab-indented formats are all detected, so you do not have to clean up your formatting first.' },
    { q: 'How large can the file be?', a: 'Up to 5 MB, which is enough for several hundred questions. The video length follows from how many questions you write.' },
    { q: 'Which voices can I use?', a: 'Five, all real Amazon Polly voices: Joanna (US English, clear and professional), Matthew (US English, warm and authoritative), Amy (British English, polished), Brian (British English, natural) and Aditi (Indian English, approachable).' },
    { q: 'How long does rendering take?', a: 'A short quiz usually renders in a few minutes, and a longer one takes longer. The project page shows the live stage, so you can leave it open and come back.' },
    FREE_BETA_FAQ,
    { q: 'Is my question file uploaded?', a: 'Yes, the text file has to reach the server to be parsed and narrated, and it is stored with your project so you can re-render it. The privacy page explains exactly what is kept and for how long. The watermark tool is the opposite: it never uploads anything.' },
    { q: 'Can I use the video commercially?', a: 'You keep ownership of the videos you generate. You are responsible for having the rights to the questions you upload, and the narration is produced by Amazon Polly, so the AWS terms apply to it too. The terms page covers the details.' },
    { q: 'What happens to my file afterwards?', a: 'Your project and its text file stay in your account so you can re-render with a different voice or design, and you can delete them at any time from the project page.' },
  ];

  ngOnInit(): void {
    const title = 'Indifferent: Story to Video, AI Shorts and Quiz Videos';
    const description =
      'Turn stories into narrated videos, cut long videos into captioned vertical clips, and make quiz videos from text. Free during beta.';
    setPageSeo(this.document, { title, description, canonical: 'https://indifferent.fun/' });
    setJsonLd(this.document, 'webpage', {
      '@context': 'https://schema.org',
      '@type': 'WebPage',
      name: title,
      url: 'https://indifferent.fun/',
      description,
    });
    const free = { '@type': 'Offer', price: '0', priceCurrency: 'USD', description: 'Free during beta' };
    setJsonLd(this.document, 'software-quiz', {
      '@context': 'https://schema.org',
      '@type': 'SoftwareApplication',
      name: 'Indifferent Quiz Video Generator',
      url: 'https://indifferent.fun/features/txt-to-video-quiz/',
      applicationCategory: 'MultimediaApplication',
      operatingSystem: 'Web',
      description: 'Turns a plain text file of multiple-choice questions into a narrated 1080p MP4 quiz video.',
      offers: free,
      featureList: ['TXT quiz file input', '5 narration voices', '1080p MP4 output', 'Question and answer slides'],
    });
    setJsonLd(this.document, 'software-shorts', {
      '@context': 'https://schema.org',
      '@type': 'SoftwareApplication',
      name: 'Indifferent AI Shorts Generator',
      url: 'https://indifferent.fun/features/ai-shorts/',
      applicationCategory: 'MultimediaApplication',
      operatingSystem: 'Web',
      description: 'Turns a video or audio file of 30 seconds to 1 hour into up to 3 captioned 9:16 clips.',
      offers: free,
    });
    setJsonLd(this.document, 'software-story', {
      '@context': 'https://schema.org',
      '@type': 'SoftwareApplication',
      name: 'Indifferent Story to Video Generator',
      url: 'https://indifferent.fun/features/story-video/',
      applicationCategory: 'MultimediaApplication',
      operatingSystem: 'Web',
      description: 'Turns a written story into a narrated 1080x1920 video with matching stock footage.',
      offers: free,
    });
    setJsonLd(this.document, 'software-watermark', {
      '@context': 'https://schema.org',
      '@type': 'SoftwareApplication',
      name: 'Indifferent Watermark Tool',
      url: 'https://indifferent.fun/features/watermark/',
      applicationCategory: 'MultimediaApplication',
      operatingSystem: 'Web',
      description: 'Adds text or logo watermarks to images and video entirely in the browser.',
      offers: free,
    });
    setJsonLd(this.document, 'faq', {
      '@context': 'https://schema.org',
      '@type': 'FAQPage',
      mainEntity: this.faqs.map((f) => ({
        '@type': 'Question',
        name: f.q,
        acceptedAnswer: { '@type': 'Answer', text: f.a },
      })),
    });
  }

  steps = [
    {
      n: '01',
      title: 'Upload',
      body: 'Drop a TXT file. We detect numbering, options, and answer keys automatically. No formatting cleanup.',
    },
    {
      n: '02',
      title: 'Choose a voice',
      body: 'Pick one of five AI narrators. Each question and each answer is read aloud in that voice.',
    },
    {
      n: '03',
      title: 'Render and download',
      body: 'We render the MP4 for you. Download it, watermark it if you like, and post it to YouTube.',
    },
  ];
  protected readonly infographic = I;
  protected readonly merge = M;
  protected readonly gif = PRODUCT_FACTS.videoToGif;

  useCases = [
    { icon: 'square-play', title: 'Shorts, Reels and TikTok creators', text: 'Cut a podcast, stream or interview into ranked vertical clips with captions burned in.', href: '/features/ai-shorts', cta: 'See AI Shorts' },
    { icon: 'pencil', title: 'Storytellers and story channels', text: 'History, mythology or motivation: paste the story, check each scene, publish the video.', href: '/features/story-video', cta: 'See story to video' },
    { icon: 'file-text', title: 'Educators and quiz makers', text: 'Turn revision questions into a narrated video students can replay.', href: '/blog/educational-video-best-practices', cta: 'Read the guide' },
    { icon: 'share-2', title: 'Quiz channels and trivia nights', text: 'Faceless quiz shows and trivia rounds, straight from a text file of questions.', href: '/blog/quiz-videos-youtube', cta: 'Read the guide' },
  ];
}
