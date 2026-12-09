import { Component, OnInit, inject } from '@angular/core';
import { DOCUMENT } from '@angular/common';
import { legalUpdatedLabel } from '../../core/config/legal';
import { PublicHeaderComponent } from '../../shared/components/public-header/public-header.component';
import { SiteFooterComponent } from '../../shared/components/site-footer/site-footer.component';
import { setPageSeo } from '../../shared/seo';

interface DocSection {
  id: string;
  n: string;
  title: string;
  /** Paragraphs shown above the list. */
  body?: string[];
  items?: string[];
  links?: { label: string; href: string }[];
}

@Component({
  selector: 'app-privacy',
  standalone: true,
  imports: [PublicHeaderComponent, SiteFooterComponent],
  styles: [`
    :host { display: block; }
    .page { background: var(--color-paper); color: var(--color-ink); font-family: var(--font-body); font-size: var(--type-md); line-height: 1.55; -webkit-font-smoothing: antialiased; }
    .wrap { width: min(var(--container), 100%); margin-inline: auto; padding-inline: var(--gutter); }
    h1, p { margin: 0; }
    h1 { font-family: var(--font-display); font-weight: 500; font-size: var(--type-display-s); line-height: 1.04; letter-spacing: var(--tracking-display); overflow-wrap: break-word; min-width: 0; text-wrap: balance; }
    .hero { padding: calc(56px + var(--space-3xl)) 0 var(--space-xl); border-bottom: 1px solid var(--color-rule); }
    .updated { margin-top: var(--space-md); color: var(--color-muted); }
    .layout { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-2xl); padding-block: var(--space-2xl) var(--space-3xl); }
    @media (min-width: 64rem) { .layout { grid-template-columns: 16rem minmax(0, 1fr); } }
    aside { display: none; }
    @media (min-width: 64rem) { aside { display: block; align-self: start; position: sticky; top: var(--space-3xl); } }
    .toc-title { margin: 0 0 var(--space-sm); font-size: var(--type-sm); color: var(--color-muted); }
    .doc-section { scroll-margin-top: var(--space-3xl); }
    .doc-section + .doc-section { margin-top: var(--space-xl); padding-top: var(--space-xl); border-top: 1px solid var(--color-rule); }
    .doc-section h2 { margin: 0; display: flex; align-items: baseline; gap: var(--space-md); }
    .doc-section h2 .n { font-family: var(--font-body); font-size: var(--type-lg); font-weight: 500; color: var(--color-accent-text); font-variant-numeric: tabular-nums; }
    .doc-section ul { margin: var(--space-md) 0 0; }
    .doc-section p.links { display: flex; flex-wrap: wrap; column-gap: var(--space-lg); }
    .doc-section p.links a { display: inline-flex; align-items: center; min-height: 44px; }
  `],
  template: `
    <div class="page hm hm-on-light">
      <app-public-header />
      <section class="hero" aria-labelledby="doc-title">
        <div class="wrap">
          <h1 id="doc-title">Privacy Policy.</h1>
          <p class="updated">Last updated: {{ updated }}</p>
        </div>
      </section>
      <main class="wrap layout">
        <aside>
          <nav aria-label="Contents">
            <p class="toc-title">Contents</p>
            <ol class="ui-toc">
              @for (s of sections; track s.id) {
                <li><a [href]="'#' + s.id"><span class="n">{{ s.n }}</span>{{ s.title }}</a></li>
              }
            </ol>
          </nav>
        </aside>
        <div class="ui-doc">
          @for (s of sections; track s.id) {
            <section [id]="s.id" class="doc-section">
              <h2><span class="n">{{ s.n }}</span><span>{{ s.title }}</span></h2>
              @for (p of s.body ?? []; track p) { <p>{{ p }}</p> }
              @if (s.items) {
                <ul>
                  @for (it of s.items; track it) {
                    <li>{{ it }}</li>
                  }
                </ul>
              }
              @if (s.links) {
                <p class="links">
                  @for (l of s.links; track l.href) {
                    <a [href]="l.href" target="_blank" rel="noopener noreferrer">{{ l.label }}</a>
                  }
                </p>
              }
              @if (s.id === 'contact') {
                <p>For privacy questions, contact <a href="mailto:support@indifferent.fun">support&#64;indifferent.fun</a></p>
              }
            </section>
          }
        </div>
      </main>
      <app-site-footer />
    </div>
  `,
})
export class PrivacyComponent implements OnInit {
  private readonly document = inject(DOCUMENT);

  ngOnInit(): void {
    setPageSeo(this.document, {
      title: 'Privacy Policy | Indifferent',
      description:
        'How Indifferent handles your data: what we collect, how uploads and accounts are stored, cookies, and your choices.',
      canonical: 'https://indifferent.fun/privacy/',
    });
  }

  currentYear = new Date().getFullYear();
  readonly updated = legalUpdatedLabel();
  sections: DocSection[] = [
    {
      id: 'who',
      n: '01',
      title: 'Who we are',
      body: [
        'Indifferent (indifferent.fun) is seven tools: the AI Shorts generator, the TXT to quiz video generator, the Story to video generator, a watermark tool, an infographic maker, a merge video tool and a video to GIF tool. It is built and run by one developer and is in beta.',
        'This policy says what the tools collect, where it goes, how long it stays and how you remove it. If something is missing, write to us at the address in section 12.',
      ],
    },
    {
      id: 'collect',
      n: '02',
      title: 'What we collect',
      body: ['The watermark tool, the infographic maker, the merge video tool and the video to GIF tool collect nothing: your files and your text stay in your browser. The other tools collect the following.'],
      items: [
        'Account details from Google sign-in: your name, email address and profile picture.',
        'Files you upload: TXT quiz files, and video or audio files for AI Shorts.',
        'What the tools make from them: transcripts, the moments chosen and their scores, rendered clips, quiz slides and videos, and thumbnails.',
        'Project records: names, the options you chose (voice, design, language, caption style, effects), status and timestamps.',
        'Post copy: when you ask for it, the title, captions and hashtags written for a clip or a Story video, and any changes you save to them, are kept with that clip or video.',
        'For Story videos: the plan made from your story (a hook, narration lines, scene descriptions, search words, and the picture you chose for each scene), and each video’s voice, caption style, status and timestamps. The story itself is not kept: see section 03.',
        'For Story videos with background music: the music file you upload, or the library track you choose, and the music volume. The file’s name is not sent to us or kept.',
        'Feedback you send with the Feedback button: the kind, your message, the page you were on and, if you give it, a reply address. To help with bug reports it also carries your browser and device (browser and version, screen and window size, language, time zone and light or dark theme) and the country our network reports. If you are signed in, it also names your account and adds a short summary of it: your email, name, how you sign in, when you joined, and how many plans, videos, Shorts and quiz projects you have, with the status of the newest few. It is emailed to our support address and not kept on the site.',
        'Your notification preferences from Settings.',
        'Your choice about product emails: whether you asked for them, when, and where (the sign-up form or Settings), and when you turned them off. For each product email we keep when it was planned and sent and whether it was delivered.',
        'Usage and technical data from Google Analytics and Amazon CloudWatch RUM: pages visited, errors and performance. Section 07 describes them.',
      ],
    },
    {
      id: 'tools',
      n: '03',
      title: 'How each tool handles your files',
      items: [
        'TXT to quiz video: the text file is uploaded and read on our servers. Amazon Polly turns each question and answer into speech, and the slides and video are rendered on AWS. The file and the result are stored with your project so you can render again.',
        'AI Shorts: the video or audio file is uploaded to private storage. Amazon Transcribe produces the transcript. The transcript is sent to a language model on Amazon Bedrock, which picks the moments. Frames sampled from the video are sent to Amazon Rekognition to find faces. FFmpeg renders the clips. The thumbnail feature sends frames to Amazon Rekognition and Amazon Bedrock.',
        'Post copy: when you ask for it, the words of one clip (from its transcript) or the narration of one Story video are sent to a language model on Amazon Bedrock, which writes a title, captions and hashtags for YouTube, TikTok and Instagram Reels. We keep what it writes and what you change, not a second copy of the words that were sent. Nothing is posted anywhere for you.',
        'Story videos, the plan: the story you write is sent to a language model on Amazon Bedrock, which writes the plan. We keep the plan and not the story, and only the story’s length is recorded. The plan’s narration lines can follow your own wording closely, and they are kept.',
        'Story videos, the pictures: when you search, our server sends the search words (the scene’s keywords, or what you type) to Pexels and Pixabay, without your name, email or account. When you make a plan, our server may also search Pixabay with each scene’s keywords to suggest a picture, the same search the picker makes when you open it. A scene whose keywords look like contact details, a link or a long number is not searched. Your browser then loads the preview pictures and clips directly from those services and the networks they use, so they can see your IP address and browser details, as any site you visit can.',
        'Story videos, the video: the pictures and clips you chose are copied into our private storage, Amazon Polly speaks the narration, and FFmpeg renders the video on AWS. Only the narration text goes to Polly. The pictures and clips are not sent to any image or face recognition service.',
        'Story videos, the music: background music is off unless you add it. If you add your own file, your browser uploads it straight to our private storage; our API is told only its size and type, not its name. FFmpeg mixes it quietly under the narration on AWS. The music is not sent to any recognition or music identification service.',
        'Infographic maker: your text, your choices and the image are all made inside your browser tab and are not uploaded. The fonts are served from indifferent.fun, not from a font service. A draft is kept in this browser’s local storage so a refresh does not lose it: use Clear saved draft in the tool, or clear this site’s data in your browser, to remove it.',
        'Watermark tool: images and video are processed inside your browser tab and are not uploaded. The first video export downloads a processing engine of about 30 MB from the jsDelivr CDN. That request does not include your file.',
        'Merge video tool: your videos, photos and music are joined inside your browser tab and are not uploaded, and nothing is saved, so refreshing the page starts over. The first join downloads the same processing engine of about 30 MB from the jsDelivr CDN. That request does not include your files.',
        'Video to GIF tool: your video is read and made into a GIF inside your browser tab and is not uploaded, and nothing is saved, so refreshing the page starts over. The first GIF downloads the same processing engine from the jsDelivr CDN. That request does not include your video.',
      ],
      body: ['We do not sell your content, and we do not use it to train any model.'],
    },
    {
      id: 'storage',
      n: '04',
      title: 'Where data is kept, and for how long',
      items: [
        'Files are kept in a private Amazon S3 bucket in the AWS Asia Pacific (Mumbai) region, with public access blocked.',
        'Project and job records are kept in Amazon DynamoDB, in the same region.',
        'AWS encrypts S3 objects and DynamoDB tables at rest, and the site and API use HTTPS.',
        'Uploaded source files move to archive storage after 30 days. Temporary working files are deleted after 7 days.',
        'Nothing else is deleted automatically. Projects, Shorts, clips and their records stay until you delete them.',
        'Deleting a project or a Short removes its stored files and its database record.',
        'For Story videos, the pictures and clips copied from Pexels and Pixabay and the narration audio are working files, so they go after 7 days. The finished video stays until you delete it, and deleting it removes the video, its working files and its record.',
        'Music you upload for a Story video but do not use in one is deleted after 7 days. Music used in a video is copied to that video’s files, stays as long as the video does, and is deleted with it.',
        'Post copy is kept with its clip or Story video, and deleting the clip’s Short or the Story video deletes its post copy with it.',
        'Story plans stay until you ask us to remove them. The app has no button to delete a plan yet.',
        'Counts of events, such as how many story plans were made or failed, are kept in Amazon CloudWatch to see how the tool is doing. They carry no name, email, account id or story text. Technical logs record account and job ids and error details, not your story text. A shared cache of picture search results holds what Pexels and Pixabay returned, not who searched.',
      ],
    },
    {
      id: 'third-party',
      n: '05',
      title: 'Services that receive your data',
      items: [
        'Amazon Web Services: hosting (Amplify), storage (S3), database (DynamoDB), compute (Lambda and Fargate), workflows (Step Functions), speech (Polly and Transcribe), AI models (Bedrock), face detection (Rekognition), email (SES) and monitoring (CloudWatch).',
        'Google: sign-in with Google, Google Analytics, Google Ads conversion measurement, Google AdSense and Google Fonts, which serves the site typefaces.',
        'Pexels and Pixabay: the photo and clip libraries behind Story videos. They receive the search words from our server, and your browser loads previews from them and the networks they use, as section 03 describes.',
        'ImprovMX: forwards email sent to support@indifferent.fun to the developer.',
        'jsDelivr: serves the video engine for the watermark tool, the merge video tool and the video to GIF tool.',
        'GitHub: hosts the public issue tracker linked from the contact page. If you post there, GitHub’s policy applies.',
      ],
    },
    {
      id: 'email',
      n: '06',
      title: 'Email',
      body: [
        'When you create an account, we send one welcome email through Amazon SES that says the account is ready and how to make a first video. Every account gets it once, as soon as its address is confirmed, whether or not you ask for product emails.',
        'We also send an email when a quiz video, a Shorts job or a story video finishes or fails. You can turn these off in Settings.',
        'Product emails are optional and off unless you ask for them, with the unticked box when you sign up or the switch in Settings. If you ask within two weeks of signing up, we send four short emails with tips over the next two weeks. After that we send occasional news about new features and offers.',
        'Every product email has an unsubscribe link that works without signing in, and your mail app may show its own unsubscribe button. You can also turn them off in Settings. Unsubscribing also cancels the emails already planned, and does not change the emails about your own videos.',
        'Product emails go through Amazon SES, like the others; no mailing list service gets your address. They carry no tracking pixels and no tracked links: we learn whether an email was delivered, bounced or marked as spam, not whether you opened it or clicked. The record of each one is kept for about 400 days. The site has no newsletter sign-up form.',
      ],
    },
    {
      id: 'cookies',
      n: '07',
      title: 'Cookies, local storage and advertising',
      items: [
        'Your choice: the first time you visit, a banner asks which optional cookies and browser storage we may use. Nothing optional is on until you turn it on, and Reject All has the same weight as Accept All. Open “Cookie preferences” in the footer or in Settings at any time to change it.',
        'We keep your choice in this browser for six months, then ask again. We also ask again if this policy or the list of optional services changes in a way that needs a new choice. The saved choice itself is stored in local storage, not in a cookie, and says only which categories you allowed.',
        'Strictly necessary (always on): your sign-in is kept in a cookie named indifferent_rt that our API sets. It is HttpOnly, so scripts on the page cannot read it, it is sent only to our sign-in address, it is replaced each time it is used and ends after 7 days of not being used, or 30 days after you signed in. A marker in local storage records that you are signed in. Signing out removes both. This category also keeps the state of a sign-in in progress, the page to return to after signing in, the progress of an upload in flight so it can resume, and your cookie choice.',
        'Analytics (off until you allow it): Google Analytics measures how the site is used, and Amazon CloudWatch RUM records sessions, errors and page performance. Google Analytics typically sets cookies such as _ga and _ga_ followed by an ID, and CloudWatch RUM sets cookies named cwr_s and cwr_u. Neither is loaded before you allow Analytics.',
        'Advertising (off until you allow it): the Google tag for Google Ads measures whether an ad led to a sign-in. When you click “Continue with Google”, it tells Google Ads that the click happened. We send no name or email with it. Google typically sets cookies such as _gcl_au for this. We also load the Google AdSense script, and Google and its partners can use cookies and similar technologies to show and measure ads. We do not use personalised ads yet, and we ask Google for non-personalised ads only.',
        'Functional (off until you allow it): local storage remembers your theme, an upload speed estimate used for time estimates, your profile details and your infographic draft. The infographic draft stays in this browser and is never sent to us. Without this choice these are not saved, and the site opens in its default theme each visit. If you had saved any of them before this banner existed, they stay untouched until you choose: they are used again if you allow Functional and deleted if you do not.',
        'If you turn a category off later, we stop using it from then on: Google tags and RUM are told to stop, ad requests are paused, and we delete the cookies and browser storage we can reach. We cannot remove cookies that Google or Amazon keep on their own domains, or cookies marked HttpOnly. Those can stay until they expire, and you can delete them in your browser settings. The script already loaded stays in the open page until you reload it.',
        'The tools keep working if you reject everything. You can also block or delete cookies in your browser settings.',
      ],
      links: [
        { label: 'How Google uses data from sites that use its services', href: 'https://policies.google.com/technologies/partner-sites' },
        { label: 'Google Ads Settings', href: 'https://myadcenter.google.com/' },
      ],
    },
    {
      id: 'rights',
      n: '08',
      title: 'Your choices',
      items: [
        'Delete any project, Short or story video whenever you like. A story plan can be removed on request.',
        'Download your finished videos and clips at any time.',
        'Turn off completion emails in Settings, and sign out to remove the sign-in cookie and marker from your browser.',
        'Turn product emails on or off in Settings, or stop them with the unsubscribe link in any of them.',
        'To get a copy of your data, correct it, or have your account deleted, email support@indifferent.fun from the address on the account. These requests are handled by hand, because the app has no delete-account button yet.',
      ],
    },
    {
      id: 'children',
      n: '09',
      title: 'Children',
      body: ['Indifferent is not directed at children, and the terms require users to be at least 13. We do not knowingly collect data from younger children.'],
    },
    {
      id: 'transfers',
      n: '10',
      title: 'Where processing happens',
      body: ['Your files and records are stored and processed in AWS Mumbai. Some services named above, such as Google, process data in other countries under their own terms.'],
    },
    {
      id: 'changes',
      n: '11',
      title: 'Changes to this policy',
      body: ['When this policy changes, the date at the top changes with it. Using the service after a change means you accept the new version.'],
    },
    { id: 'contact', n: '12', title: 'Contact' },
  ];
}
