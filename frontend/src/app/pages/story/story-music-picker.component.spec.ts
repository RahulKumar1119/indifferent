import { HttpErrorResponse, HttpEventType, HttpResponse } from '@angular/common/http';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { Subject, of, throwError } from 'rxjs';
import { MUSIC_LIMITS, STORY_ICONS, VideoServiceSpy, videoServiceSpy } from './story-plan-fixtures.spec';
import { StoryMusicPickerComponent } from './story-music-picker.component';
import { MusicState, musicOff } from './story-music';
import { MusicLibrary, MusicLimits, MusicUploadLink } from './story-video.models';
import { StoryVideoService } from './story-video.service';

const LINK: MusicUploadLink = {
  uploadKey: 'storyvideo-music/u1/0190.mp3',
  uploadUrl: 'https://bucket.s3.ap-south-1.amazonaws.com/storyvideo-music/u1/0190.mp3?sig',
  contentType: 'audio/mpeg',
  expiresIn: 900,
};
const LIBRARY: MusicLibrary = {
  enabled: true,
  provider: 'curated',
  tracks: [
    { id: 'calm-piano', title: 'Calm piano', artist: 'A. Player', mood: 'calm', seconds: 125, attribution: 'Calm piano by A. Player', license: 'CC BY 4.0', sourceUrl: 'https://example.org/calm' },
    { id: 'pix-1', title: 'Shortlist track', seconds: 61, attribution: 'By someone', license: 'Pixabay Content License', sourceUrl: 'https://pixabay.com/music/x', warning: 'NOT APPROVED FOR USER DISTRIBUTION' },
  ],
};

describe('StoryMusicPickerComponent (#334)', () => {
  let svc: VideoServiceSpy;
  let fixture: ComponentFixture<StoryMusicPickerComponent>;
  let el: HTMLElement;
  let emitted: MusicState[];

  beforeEach(async () => {
    svc = videoServiceSpy();
    await TestBed.configureTestingModule({
      imports: [StoryMusicPickerComponent],
      providers: [{ provide: StoryVideoService, useValue: svc }, STORY_ICONS],
    }).compileComponents();
  });
  afterEach(() => fixture?.destroy());

  /** Mounts the picker the way the panel holds it: each change is fed back in as the value. */
  async function mount(value: MusicState = musicOff(0.25), limits: MusicLimits = MUSIC_LIMITS): Promise<void> {
    emitted = [];
    fixture = TestBed.createComponent(StoryMusicPickerComponent);
    fixture.componentRef.setInput('limits', limits);
    fixture.componentRef.setInput('value', value);
    fixture.componentInstance.valueChange.subscribe((v) => {
      emitted.push(v);
      fixture.componentRef.setInput('value', v);
    });
    el = fixture.nativeElement;
    await settle();
  }
  async function settle(): Promise<void> {
    for (let i = 0; i < 4; i++) {
      fixture.detectChanges();
      await new Promise((r) => setTimeout(r, 0));
    }
    fixture.detectChanges();
  }
  const q = <T extends HTMLElement = HTMLElement>(id: string) => el.querySelector<T>(`[data-testid="${id}"]`);
  const last = () => emitted[emitted.length - 1];
  const text = () => el.textContent!.replace(/\s+/g, ' ');

  async function choose(mode: 'off' | 'upload' | 'library'): Promise<void> {
    q<HTMLInputElement>(`music-${mode}`)!.click();
    await settle();
  }
  async function pickFile(file: File): Promise<void> {
    const input = q<HTMLInputElement>('music-file-input')!;
    const dt = new DataTransfer();
    dt.items.add(file);
    input.files = dt.files;
    input.dispatchEvent(new Event('change'));
    // The browser tries to read the file's length first; a fake file fails fast.
    await new Promise((r) => setTimeout(r, 50));
    await settle();
  }
  const mp3 = (name = 'My secret song.mp3', size = 2048) => new File([new Uint8Array(size)], name, { type: 'audio/mpeg' });
  const uploaded = () =>
    of({ type: HttpEventType.UploadProgress, loaded: 1024, total: 2048 } as const, new HttpResponse({ status: 200 })) as never;

  it('is off by default and offers no music, your own music and the library, with no volume yet', async () => {
    await mount();
    expect(q<HTMLInputElement>('music-off')!.checked).toBeTrue();
    expect(q('music-upload')).toBeTruthy();
    expect(q('music-library')).toBeTruthy();
    expect(q('music-volume')).toBeNull();
    expect(text()).toContain('MP3, M4A or WAV, up to 25 MB');
    expect(svc.musicLibrary).not.toHaveBeenCalled();
  });

  it('offers no library when there is none', async () => {
    await mount(musicOff(0.25), { ...MUSIC_LIMITS, library: undefined });
    expect(q('music-library')).toBeNull();
  });

  describe('your own music', () => {
    it('uploads straight to storage, tells the API only the size, type and extension, and keeps the key', async () => {
      svc.musicUploadLink.and.returnValue(of(LINK));
      svc.putMusic.and.returnValue(uploaded());
      await mount();
      await choose('upload');
      expect(q('music-rights')!.textContent).toContain('A file you upload but do not use is deleted after 7 days. You can upload 20 files a day.');
      const file = mp3();
      await pickFile(file);
      expect(svc.musicUploadLink).toHaveBeenCalledOnceWith({ contentType: 'audio/mpeg', size: 2048, fileName: 'music.mp3' });
      expect(JSON.stringify(svc.musicUploadLink.calls.argsFor(0))).not.toContain('secret');
      expect(svc.putMusic).toHaveBeenCalledOnceWith(LINK, file);
      expect(last().busy).toBeFalse();
      expect(last().upload!.key).toBe(LINK.uploadKey);
      expect(q('music-file')!.textContent).toBe('My secret song.mp3');
      expect(el.querySelector('audio')).toBeTruthy();
      expect(q('music-volume-value')!.textContent).toBe('25%');
    });

    it('shows progress while sending, and can stop it', async () => {
      const put = new Subject<never>();
      svc.musicUploadLink.and.returnValue(of(LINK));
      svc.putMusic.and.returnValue(put);
      await mount();
      await choose('upload');
      await pickFile(mp3());
      expect(last().busy).toBeTrue();
      expect(q('music-progress')!.textContent).toContain('Uploading My secret song.mp3: 0%');
      put.next({ type: HttpEventType.UploadProgress, loaded: 512, total: 2048 } as never);
      await settle();
      expect(q('music-progress')!.textContent).toContain('25%');
      q<HTMLButtonElement>('music-cancel')!.click();
      await settle();
      expect(put.observed).toBeFalse();
      expect(last().busy).toBeFalse();
      expect(last().upload).toBeUndefined();
      expect(q('music-error')!.textContent).toContain('The upload was stopped');
    });

    it('refuses a file that is too large or not music before anything is sent', async () => {
      await mount();
      await choose('upload');
      await pickFile(mp3('big.mp3', 25 * 1024 * 1024 + 1));
      expect(q('music-error')!.textContent).toContain('That file is larger than 25 MB');
      await pickFile(new File([new Uint8Array(10)], 'clip.ogg', { type: 'audio/ogg' }));
      expect(q('music-error')!.textContent).toContain('Choose an MP3, M4A or WAV file.');
      expect(svc.musicUploadLink).not.toHaveBeenCalled();
    });

    it("says when today's uploads are used up and keeps the file chosen before", async () => {
      svc.musicUploadLink.and.returnValue(of(LINK));
      svc.putMusic.and.returnValue(uploaded());
      await mount();
      await choose('upload');
      await pickFile(mp3('first.mp3'));
      svc.musicUploadLink.and.returnValue(throwError(() => new HttpErrorResponse({ status: 429, error: { code: 'QUOTA_EXCEEDED' } })));
      await pickFile(mp3('second.mp3'));
      expect(q('music-error')!.textContent).toContain('You have uploaded 20 music files today, which is the limit.');
      expect(last().busy).toBeFalse();
      expect(last().upload!.name).toBe('first.mp3');
    });

    it('starts over when drawn again in the middle of an upload', async () => {
      await mount({ mode: 'upload', volume: 0.25, busy: true });
      expect(last()).toEqual({ mode: 'upload', volume: 0.25, busy: false, upload: undefined });
    });
  });

  describe('the library', () => {
    it('loads once when chosen, lists tracks with their licence and credit, and marks one not approved', async () => {
      svc.musicLibrary.and.returnValue(of(LIBRARY));
      await mount();
      await choose('library');
      await choose('off');
      await choose('library');
      expect(svc.musicLibrary).toHaveBeenCalledTimes(1);
      expect(text()).toContain('Calm piano');
      expect(text()).toContain('A. Player · calm · 2:05');
      expect(text()).toContain('CC BY 4.0. Calm piano by A. Player');
      const warnings = el.querySelectorAll('[data-testid="music-warning"]');
      expect(warnings.length).toBe(1);
      expect(warnings[0].textContent).toBe('NOT APPROVED FOR USER DISTRIBUTION');
      expect(last().trackId).toBeUndefined();
    });

    it('chooses a track, links to where it comes from, and offers the volume', async () => {
      svc.musicLibrary.and.returnValue(of(LIBRARY));
      await mount();
      await choose('library');
      el.querySelector<HTMLInputElement>('[data-track="calm-piano"] input')!.click();
      await settle();
      expect(last()).toEqual(jasmine.objectContaining({ mode: 'library', trackId: 'calm-piano', trackTitle: 'Calm piano' }));
      const link = q<HTMLAnchorElement>('music-source')!;
      expect(link.href).toBe('https://example.org/calm');
      expect(link.rel).toContain('noopener');
      expect(q('music-volume')).toBeTruthy();
    });

    it('forgets a chosen track the library no longer has', async () => {
      svc.musicLibrary.and.returnValue(of({ ...LIBRARY, tracks: [] }));
      await mount({ mode: 'library', volume: 0.25, busy: false, trackId: 'gone', trackTitle: 'Gone' });
      expect(last().trackId).toBeUndefined();
      expect(q('music-library-empty')).toBeTruthy();
    });

    it('says when the library cannot be loaded, and tries again', async () => {
      svc.musicLibrary.and.returnValue(throwError(() => new HttpErrorResponse({ status: 500 })));
      await mount();
      await choose('library');
      expect(q('music-library-error')).toBeTruthy();
      svc.musicLibrary.and.returnValue(of(LIBRARY));
      Array.from(el.querySelectorAll('button')).find((b) => b.textContent!.includes('Try again'))!.click();
      await settle();
      expect(svc.musicLibrary).toHaveBeenCalledTimes(2);
      expect(text()).toContain('Calm piano');
    });
  });

  it('sets the volume from 5 to 100 percent', async () => {
    svc.musicLibrary.and.returnValue(of(LIBRARY));
    await mount({ mode: 'library', volume: 0.25, busy: false, trackId: 'calm-piano', trackTitle: 'Calm piano' });
    const range = q<HTMLInputElement>('music-volume')!;
    expect(range.min).toBe('5');
    expect(range.max).toBe('100');
    range.value = '60';
    range.dispatchEvent(new Event('input'));
    await settle();
    expect(last().volume).toBe(0.6);
    expect(q('music-volume-value')!.textContent).toBe('60%');
    expect(range.getAttribute('aria-valuetext')).toBe('60 percent');
  });

  it('locks every control while the video is starting', async () => {
    await mount();
    fixture.componentRef.setInput('disabled', true);
    await settle();
    expect(el.querySelector('fieldset')!.disabled).toBeTrue();
    expect(q<HTMLInputElement>('music-upload')!.matches(':disabled')).toBeTrue();
  });

  it('gives every option a 44px target', async () => {
    await mount();
    for (const label of Array.from(el.querySelectorAll<HTMLElement>('.opt'))) {
      expect(label.getBoundingClientRect().height).toBeGreaterThanOrEqual(44);
    }
  });
});
