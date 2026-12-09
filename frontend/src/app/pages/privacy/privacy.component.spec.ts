import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { legalUpdatedLabel } from '../../core/config/legal';
import { PrivacyComponent } from './privacy.component';

describe('PrivacyComponent', () => {
  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [PrivacyComponent],
      providers: [provideRouter([])],
    }).compileComponents();
  });

  afterEach(() => {
    document.head.querySelectorAll('link[rel="canonical"]').forEach((el) => el.remove());
  });

  function render(): HTMLElement {
    const fixture = TestBed.createComponent(PrivacyComponent);
    fixture.detectChanges();
    return fixture.nativeElement as HTMLElement;
  }

  it('is dated from the legal date constant and has one heading', () => {
    const page = render();

    expect(page.querySelectorAll('h1').length).toBe(1);
    expect(page.textContent).toContain(`Last updated: ${legalUpdatedLabel()}`);
    expect(page.textContent).not.toContain('January 2025');
  });

  it('covers each topic the AdSense and privacy review asks about', () => {
    const page = render();
    const headings = Array.from(page.querySelectorAll('section h2')).map((h) => h.textContent!.replace(/^\s*\d+\s*/, '').trim());

    expect(headings).toEqual([
      'Who we are',
      'What we collect',
      'How each tool handles your files',
      'Where data is kept, and for how long',
      'Services that receive your data',
      'Email',
      'Cookies, local storage and advertising',
      'Your choices',
      'Children',
      'Where processing happens',
      'Changes to this policy',
      'Contact',
    ]);
  });

  it('lists all seven tools without a not-yet-available hedge on Story videos', () => {
    const text = render().textContent!;
    expect(text).toContain('is seven tools: the AI Shorts generator, the TXT to quiz video generator, the Story to video generator, a watermark tool, an infographic maker, a merge video tool and a video to GIF tool');
    expect(text).not.toContain('being introduced');
    expect(text).not.toContain('may not be available to every account yet');
  });

  describe('Story videos', () => {
    const text = () => render().textContent!.replace(/\s+/g, ' ');

    it('says the story is sent to Bedrock, is not kept, and that the plan made from it is', () => {
      const t = text();
      expect(t).toContain('the story you write is sent to a language model on Amazon Bedrock');
      expect(t).toContain('We keep the plan and not the story, and only the story’s length is recorded');
      expect(t).toContain('The plan’s narration lines can follow your own wording closely, and they are kept');
      expect(t).toContain('The story itself is not kept');
    });

    it('says what Pexels and Pixabay receive, and what the browser loads from them directly', () => {
      const t = text();
      expect(t).toContain('our server sends the search words (the scene’s keywords, or what you type) to Pexels and Pixabay, without your name, email or account');
      expect(t).toContain('When you make a plan, our server may also search Pixabay with each scene’s keywords to suggest a picture, the same search the picker makes when you open it');
      expect(t).toContain('A scene whose keywords look like contact details, a link or a long number is not searched');
      expect(t).toContain('Your browser then loads the preview pictures and clips directly from those services and the networks they use');
      expect(t).toContain('they can see your IP address and browser details');
      expect(t).toContain('Pexels and Pixabay: the photo and clip libraries behind Story videos');
    });

    it('says only the narration text goes to Polly and the pictures go to no recognition service', () => {
      const t = text();
      expect(t).toContain('Only the narration text goes to Polly');
      expect(t).toContain('The pictures and clips are not sent to any image or face recognition service');
    });

    it('states retention as the storage rules implement it, and admits plans have no delete button', () => {
      const t = text();
      expect(t).toContain('the narration audio are working files, so they go after 7 days');
      expect(t).toContain('The finished video stays until you delete it, and deleting it removes the video, its working files and its record');
      expect(t).toContain('Story plans stay until you ask us to remove them. The app has no button to delete a plan yet');
      expect(t).toContain('A story plan can be removed on request');
    });

    it('says the metrics, logs and cache hold no personal data, and no more than that', () => {
      const t = text();
      expect(t).toContain('They carry no name, email, account id or story text');
      expect(t).toContain('Technical logs record account and job ids and error details, not your story text');
      expect(t).toContain('holds what Pexels and Pixabay returned, not who searched');
      expect(t).not.toMatch(/no logs|logs nothing|anonymous/i);
    });

    it('includes story videos in the emails it describes', () => {
      expect(text()).toContain('when a quiz video, a Shorts job or a story video finishes or fails');
    });

    it('uses no em dash and no emoji', () => {
      const raw = render().textContent!;
      expect(raw).not.toContain('\u2014');
      expect(raw).not.toMatch(/[\u{1F300}-\u{1FAFF}\u{2600}-\u{27BF}]/u);
    });
  });

  it('keeps the section numbers that the text refers to (section 03, section 07, section 12)', () => {
    const page = render();
    const numberOf = (id: string) => page.querySelector(`section#${id} h2 span:first-child`)!.textContent!.trim();
    expect(numberOf('tools')).toBe('03');
    expect(numberOf('cookies')).toBe('07');
    expect(numberOf('contact')).toBe('12');
    const t = page.textContent!;
    expect(t).toContain('see section 03');
    expect(t).toContain('Section 07 describes them');
    expect(t).toContain('the address in section 12');
  });

  it('names every service that touches user data', () => {
    const text = render().textContent!;

    for (const service of [
      'Amazon S3',
      'Amazon DynamoDB',
      'Amazon Polly',
      'Amazon Transcribe',
      'Amazon Bedrock',
      'Amazon Rekognition',
      'Amazon SES',
      'Pexels',
      'Pixabay',
      'CloudWatch RUM',
      'Google Analytics',
      'Google Ads',
      'Google AdSense',
      'Google Fonts',
      'ImprovMX',
      'jsDelivr',
      'FFmpeg',
    ]) {
      expect(text).withContext(service).toContain(service);
    }
  });

  it('states retention exactly as the storage rules implement it', () => {
    const text = render().textContent!;

    expect(text).toContain('move to archive storage after 30 days');
    expect(text).toContain('Temporary working files are deleted after 7 days');
    expect(text).toContain('Nothing else is deleted automatically');
    expect(text).toContain('Deleting a project or a Short removes its stored files and its database record');
    expect(text).toContain('Asia Pacific (Mumbai)');
  });

  it('does not promise anything the product does not do', () => {
    const text = render().textContent!;

    // No claim of cookie-free operation, instant or automatic deletion, or a mailing list.
    expect(text).not.toMatch(/essential cookies/i);
    expect(text).not.toMatch(/deleted within \d+ days/i);
    expect(text).not.toMatch(/delete (your )?(account|data) (at any time|instantly|automatically)/i);
    expect(text).toContain('the app has no delete-account button yet');
    expect(text).toContain('The site has no newsletter sign-up form.');
    expect(text).toContain('We do not sell your content');
    expect(text).not.toContain('There is no cookie banner');
    expect(text).toContain('a cookie named indifferent_rt that our API sets');
  });

  it('describes product emails as they work: opt-in, unsubscribe, no tracking, kept 400 days (#370)', () => {
    const text = render().textContent!;
    expect(text).toContain('Product emails are optional and off unless you ask for them');
    expect(text).toContain('Every account gets it once, as soon as its address is confirmed, whether or not you ask for product emails.');
    expect(text).toContain('we send four short emails with tips over the next two weeks');
    expect(text).toContain('unsubscribe link that works without signing in');
    expect(text).toContain('cancels the emails already planned');
    expect(text).toContain('no tracking pixels and no tracked links');
    expect(text).toContain('about 400 days');
    expect(text).not.toContain('We send no marketing email');
  });

  it('discloses the Google Ads conversion on the sign-in click, and what it does not send', () => {
    const text = render().textContent!;

    expect(text).toContain('Google Ads conversion measurement');
    expect(text).toContain('When you click “Continue with Google”');
    expect(text).toContain('We send no name or email with it');
  });

  it('says the infographic maker keeps your text in the browser, and what it keeps in local storage', () => {
    const text = render().textContent!;
    expect(text).toContain('Infographic maker: your text, your choices and the image are all made inside your browser tab and are not uploaded');
    expect(text).toContain('Clear saved draft');
    expect(text).toContain('The infographic draft stays in this browser and is never sent to us');
    expect(text).toContain('never sent to us');
  });

  it('says the watermark tool keeps files in the browser, and what its one request is', () => {
    const text = render().textContent!;

    expect(text).toContain('The watermark tool, the infographic maker, the merge video tool and the video to GIF tool collect nothing');
    expect(text).toContain('about 30 MB from the jsDelivr CDN');
    expect(text).toContain('That request does not include your file');
  });

  it('says the merge video tool keeps files in the browser, saves nothing, and what its one request is', () => {
    const text = render().textContent!;
    expect(text).toContain('Merge video tool: your videos, photos and music are joined inside your browser tab and are not uploaded');
    expect(text).toContain('refreshing the page starts over');
    expect(text).toContain('jsDelivr: serves the video engine for the watermark tool, the merge video tool and the video to GIF tool');
  });
  it('says the video to GIF tool keeps the video in the browser, saves nothing, and what its one request is', () => {
    const text = render().textContent!;
    expect(text).toContain('Video to GIF tool: your video is read and made into a GIF inside your browser tab and is not uploaded');
    expect(text).toContain('The first GIF downloads the same processing engine from the jsDelivr CDN. That request does not include your video.');
  });

  it('describes Story background music as it works: off by default, no file name, 7 days unused, deleted with the video (#334)', () => {
    const text = render().textContent!;
    expect(text).toContain('background music is off unless you add it');
    expect(text).toContain('our API is told only its size and type, not its name');
    expect(text).toContain('The file’s name is not sent to us or kept');
    expect(text).toContain('not sent to any recognition or music identification service');
    expect(text).toContain('Music you upload for a Story video but do not use in one is deleted after 7 days');
    expect(text).toContain('stays as long as the video does, and is deleted with it');
  });
  it('says what a feedback message carries and that it is emailed, not kept', () => {
    const text = render().textContent!;
    expect(text).toContain('Feedback you send with the Feedback button');
    expect(text).toContain('browser and version, screen and window size, language, time zone and light or dark theme');
    expect(text).toContain('If you are signed in, it also names your account and adds a short summary of it');
    expect(text).toContain('It is emailed to our support address and not kept on the site.');
  });
  it('gives a contact address and opens external links safely', () => {
    const page = render();

    expect(page.querySelector('a[href="mailto:support@indifferent.fun"]')).not.toBeNull();
    const external = Array.from(page.querySelectorAll('a[href^="http"]')) as HTMLAnchorElement[];
    expect(external.length).toBeGreaterThanOrEqual(2);
    for (const a of external) {
      expect(a.getAttribute('target')).toBe('_blank');
      expect(a.getAttribute('rel')?.split(/\s+/)).toContain('noopener');
      expect(a.textContent!.trim().length).toBeGreaterThan(5);
    }
  });

  it('sets its own title, description and canonical URL', () => {
    render();

    expect(document.title).toBe('Privacy Policy | Indifferent');
    expect(document.head.querySelector('link[rel="canonical"]')?.getAttribute('href')).toBe('https://indifferent.fun/privacy/');
  });

  describe('cookies and consent', () => {
    function cookies(): string {
      return Array.from(render().querySelectorAll('#cookies li')).map((li) => li.textContent).join('\n');
    }
    it('describes the banner, the six months, the categories and how to change the choice', () => {
      const t = cookies();
      expect(t).toContain('Nothing optional is on until you turn it on');
      expect(t).toContain('Reject All has the same weight as Accept All');
      expect(t).toContain('“Cookie preferences” in the footer or in Settings');
      expect(t).toContain('for six months, then ask again');
      for (const c of ['Strictly necessary', 'Analytics', 'Advertising', 'Functional']) expect(t).toContain(c);
    });
    it('names the third parties and says nothing loads before the choice', () => {
      const t = cookies();
      for (const n of ['Google Analytics', 'Amazon CloudWatch RUM', 'Google Ads', 'Google AdSense']) expect(t).toContain(n);
      expect(t).toContain('Neither is loaded before you allow Analytics');
      expect(t).toContain('We do not use personalised ads yet');
    });
    it('names only cookies that are documented or observed, and as examples', () => {
      const t = cookies();
      expect(t).toContain('typically sets cookies such as _ga');
      expect(t).toContain('cwr_s and cwr_u');
      expect(t).toContain('such as _gcl_au');
    });
    it('is honest about what withdrawal cannot remove', () => {
      const t = cookies();
      expect(t).toContain('cannot remove cookies that Google or Amazon keep on their own domains');
      expect(t).toContain('HttpOnly');
      expect(t).not.toMatch(/all cookies (are|were) (deleted|removed)/i);
    });
    it('treats sign-in storage as strictly necessary and keeps older saved values untouched until a choice', () => {
      const t = cookies();
      expect(t).toContain('a cookie named indifferent_rt that our API sets');
      expect(t).toContain('It is HttpOnly');
      expect(t).toContain('they stay untouched until you choose');
    });
  });
});
