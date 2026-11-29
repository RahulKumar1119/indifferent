import { TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { provideHttpClientTesting } from '@angular/common/http/testing';
import { provideRouter } from '@angular/router';
import { provideLucideIcons } from '@lucide/angular';
import {
  LucideChevronDown, LucideChevronUp, LucideDownload, LucideFilm, LucideGripVertical, LucideLock, LucideMusic2, LucidePause, LucidePlay, LucideShieldCheck, LucideTrash2, LucideUpload, LucideUserX, LucideX,
} from '@lucide/angular';
import { MergeVideoComponent } from './merge-video.component';

async function pngFile(name: string, w = 8, h = 4): Promise<File> {
  const c = document.createElement('canvas');
  c.width = w;
  c.height = h;
  c.getContext('2d')!.fillRect(0, 0, w, h);
  const blob: Blob = await new Promise((r) => c.toBlob((b) => r(b!), 'image/png'));
  return new File([blob], name, { type: 'image/png' });
}

describe('MergeVideoComponent', () => {
  let fetchSpy: jasmine.Spy;

  function create() {
    TestBed.configureTestingModule({
      imports: [MergeVideoComponent],
      providers: [
        provideRouter([]),
        provideHttpClient(),
        provideHttpClientTesting(),
        provideLucideIcons(LucideChevronDown, LucideChevronUp, LucideDownload, LucideFilm, LucideGripVertical, LucideLock, LucideMusic2, LucidePause, LucidePlay, LucideShieldCheck, LucideTrash2, LucideUpload, LucideUserX, LucideX),
      ],
    });
    const fixture = TestBed.createComponent(MergeVideoComponent);
    fixture.detectChanges();
    return { fixture, cmp: fixture.componentInstance, el: fixture.nativeElement as HTMLElement };
  }

  beforeEach(() => {
    // The page must not send anything over the network on load or when files are added.
    fetchSpy = spyOn(window, 'fetch').and.callFake(() => Promise.reject(new Error('blocked in test')));
  });

  it('starts with the drop area and the privacy note, and loads no engine', () => {
    const { el } = create();
    expect(el.querySelector('[data-testid="upload"]')).toBeTruthy();
    expect(el.querySelector('[data-testid="local-note"]')?.textContent).toContain('never uploaded');
    expect(el.querySelector('[data-testid="clips"]')).toBeNull();
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it('adds photos, lists them in order and sums their seconds', async () => {
    const { fixture, cmp, el } = create();
    await cmp.addFiles([await pngFile('one.png'), await pngFile('two.png')]);
    fixture.detectChanges();
    const rows = el.querySelectorAll('[data-testid="clips"] li');
    expect(rows.length).toBe(2);
    expect(rows[0].textContent).toContain('one.png');
    expect(el.querySelector('[data-testid="summary"]')?.textContent).toContain('2 files');
    expect(el.querySelector('[data-testid="summary"]')?.textContent).toContain('0:06');
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it('rejects unsupported files with a message', async () => {
    const { fixture, cmp, el } = create();
    await cmp.addFiles([new File(['x'], 'notes.pdf', { type: 'application/pdf' })]);
    fixture.detectChanges();
    expect(cmp.items.length).toBe(0);
    expect(el.querySelector('[data-testid="add-error"]')?.textContent).toContain('notes.pdf');
  });

  it('reorders with the buttons and removes a clip', async () => {
    const { fixture, cmp, el } = create();
    await cmp.addFiles([await pngFile('a.png'), await pngFile('b.png'), await pngFile('c.png')]);
    fixture.detectChanges();
    (el.querySelector('button[aria-label="Move a.png down"]') as HTMLButtonElement).click();
    fixture.detectChanges();
    expect(cmp.items.map((i) => i.name)).toEqual(['b.png', 'a.png', 'c.png']);
    expect((el.querySelector('button[aria-label="Move b.png up"]') as HTMLButtonElement).disabled).toBeTrue();
    (el.querySelector('button[aria-label="Remove c.png"]') as HTMLButtonElement).click();
    fixture.detectChanges();
    expect(cmp.items.map((i) => i.name)).toEqual(['b.png', 'a.png']);
  });

  it('keeps a photo\'s seconds between 1 and 10', async () => {
    const { cmp } = create();
    await cmp.addFiles([await pngFile('a.png')]);
    const item = cmp.items[0];
    expect(item.duration).toBe(3);
    cmp.setPhotoSeconds(item, 99);
    expect(item.duration).toBe(10);
    cmp.setPhotoSeconds(item, 0);
    expect(item.duration).toBe(1);
  });

  it('refuses to export past 10 minutes of output and says why', async () => {
    const { fixture, cmp, el } = create();
    await cmp.addFiles([await pngFile('a.png')]);
    // Stand in for a long video, which a test cannot decode quickly.
    cmp.items[0].duration = 601;
    cmp.items = [...cmp.items];
    fixture.detectChanges();
    expect(el.querySelector('[data-testid="limit-error"]')?.textContent).toContain('10 minutes');
    expect((el.querySelector('[data-testid="export"]') as HTMLButtonElement).disabled).toBeTrue();
  });

  it('stops at 20 files', async () => {
    const { cmp } = create();
    const files: File[] = [];
    for (let i = 0; i < 21; i++) files.push(await pngFile(`p${i}.png`, 2, 2));
    await cmp.addFiles(files);
    expect(cmp.items.length).toBe(20);
    expect(cmp.addError).toContain('20 files');
  });

  it('shows the output size for the chosen shape', async () => {
    const { fixture, cmp, el } = create();
    await cmp.addFiles([await pngFile('a.png')]);
    cmp.shape = '9:16';
    cmp.resolution = 720;
    fixture.detectChanges();
    expect(el.textContent).toContain('720×1280');
  });

  it('clears the list on start over', async () => {
    const { fixture, cmp, el } = create();
    await cmp.addFiles([await pngFile('a.png')]);
    cmp.startOver();
    fixture.detectChanges();
    expect(cmp.items.length).toBe(0);
    expect(el.querySelector('[data-testid="clips"]')).toBeNull();
  });
});
