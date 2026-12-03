import {
  GIF_MAX_SECONDS,
  GifOptions,
  buildGifArgs,
  buildPaletteArgs,
  defaultWidth,
  engineInputName,
  fileProblem,
  formatBytes,
  formatTime,
  gifFileName,
  heightFor,
  initialSelection,
  isAcceptedVideo,
  maxSelection,
  outputSeconds,
  parseProgressSeconds,
  parseTime,
  parseVideoInfo,
  selectionProblem,
  widthsFor,
} from './gif-plan';

const opts = (o: Partial<GifOptions> = {}): GifOptions => ({ start: 1, end: 4, width: 480, fps: 15, speed: 1, ...o });

describe('gif-plan', () => {
  it('builds the two passes: palette with a progress output, then the GIF with that palette', () => {
    const p1 = buildPaletteArgs(opts({ start: 2.2, end: 3.8 }), 'input.mp4');
    expect(p1).toEqual([
      '-hide_banner', '-ss', '2.2', '-t', '1.6', '-i', 'input.mp4',
      '-filter_complex', '[0:v]fps=15,scale=480:-1:flags=lanczos,split[a][b];[a]palettegen=stats_mode=diff[p]',
      '-map', '[p]', '-frames:v', '1', 'palette.png',
      '-map', '[b]', '-f', 'null', '-',
    ]);
    const p2 = buildGifArgs(opts({ start: 2.2, end: 3.8, speed: 2, fps: 10, width: 320 }), 'input.mov');
    expect(p2).toEqual([
      '-hide_banner', '-ss', '2.2', '-t', '1.6', '-i', 'input.mov', '-i', 'palette.png',
      '-filter_complex', '[0:v]setpts=PTS/2,fps=10,scale=320:-1:flags=lanczos[x];[x][1:v]paletteuse=dither=bayer:bayer_scale=5:diff_mode=rectangle',
      '-loop', '0', '-an', 'out.gif',
    ]);
  });

  it('never puts the user file name into a command', () => {
    expect(engineInputName({ name: 'my holiday; rm -rf.MOV', type: '' })).toBe('input.mov');
    expect(engineInputName({ name: 'clip', type: 'video/webm' })).toBe('input.webm');
    expect(engineInputName({ name: 'clip', type: 'video/x-matroska' })).toBe('input.mkv');
    expect(engineInputName({ name: 'clip.avi', type: 'video/mp4' })).toBe('input.mp4');
  });

  it('accepts MP4, MOV, WebM, MKV and M4V, by extension first', () => {
    for (const n of ['a.mp4', 'a.MOV', 'a.webm', 'a.mkv', 'a.m4v']) expect(isAcceptedVideo({ name: n, type: '' })).withContext(n).toBeTrue();
    expect(isAcceptedVideo({ name: 'a.avi', type: 'video/mp4' })).toBeFalse();
    expect(isAcceptedVideo({ name: 'noext', type: 'video/quicktime' })).toBeTrue();
    expect(isAcceptedVideo({ name: 'noext', type: 'image/gif' })).toBeFalse();
  });

  it('refuses unsupported, empty and over-500 MB files', () => {
    expect(fileProblem({ name: 'a.avi', type: '', size: 10 })).toContain('is not a supported video');
    expect(fileProblem({ name: 'a.mp4', type: '', size: 0 })).toContain('is empty');
    expect(fileProblem({ name: 'a.mp4', type: '', size: 500 * 1024 * 1024 + 1 })).toContain('larger than 500 MB');
    expect(fileProblem({ name: 'a.mp4', type: '', size: 500 * 1024 * 1024 })).toBe('');
  });

  it('limits the GIF to 20 seconds of output, so slower speed allows less video', () => {
    expect(GIF_MAX_SECONDS).toBe(20);
    expect(outputSeconds({ start: 0, end: 10, speed: 0.5 })).toBe(20);
    expect(maxSelection(2)).toBe(40);
    expect(selectionProblem(opts({ start: 0, end: 20 }), 60)).toBe('');
    expect(selectionProblem(opts({ start: 0, end: 20.5 }), 60)).toContain('up to 20 seconds');
    expect(selectionProblem(opts({ start: 0, end: 12, speed: 0.5 }), 60)).toContain('select up to 0:10.0');
    expect(selectionProblem(opts({ start: 0, end: 40, speed: 2 }), 60)).toBe('');
  });

  it('checks the start, the end and every setting', () => {
    expect(selectionProblem(opts(), 0)).toContain('not known');
    expect(selectionProblem(opts({ start: -1 }), 10)).toContain('before the beginning');
    expect(selectionProblem(opts({ end: 11 }), 10)).toContain('after the video ends');
    expect(selectionProblem(opts({ start: 4, end: 4.1 }), 10)).toContain('after the start');
    expect(selectionProblem(opts({ end: NaN }), 10)).toContain('Enter a start');
    expect(selectionProblem(opts({ fps: 30 }), 10)).toContain('frame rate');
    expect(selectionProblem(opts({ speed: 3 }), 10)).toContain('speed');
    expect(selectionProblem(opts({ width: 1080 }), 10)).toContain('up to 720');
  });

  it('offers only widths up to the video width', () => {
    expect(widthsFor(1920)).toEqual([240, 320, 480, 720]);
    expect(widthsFor(400)).toEqual([240, 320]);
    expect(widthsFor(200)).toEqual([200]);
    expect(defaultWidth(1920)).toBe(480);
    expect(defaultWidth(400)).toBe(320);
    expect(heightFor(480, 1280, 720)).toBe(270);
    expect(heightFor(320, 720, 1280)).toBe(569);
  });

  it('starts with the first 5 seconds, or the whole video when shorter', () => {
    expect(initialSelection(60)).toEqual({ start: 0, end: 5 });
    expect(initialSelection(3.456)).toEqual({ start: 0, end: 3.46 });
  });

  it('reads FFmpeg progress and what it says about a video', () => {
    expect(parseProgressSeconds('frame=  12 fps=0.0 q=-0.0 size=N/A time=00:00:01.20 bitrate=N/A')).toBe(1.2);
    expect(parseProgressSeconds('Stream mapping:')).toBeNull();
    const log = [
      "Input #0, matroska,webm, from 'input.mkv':",
      '  Duration: 00:00:06.00, start: 0.000000, bitrate: 312 kb/s',
      '    Stream #0:0: Video: mpeg4 (Simple Profile), yuv420p, 480x270 [SAR 1:1 DAR 16:9], 25 fps, 25 tbr, 1k tbn',
      'At least one output file must be specified',
    ].join('\n');
    expect(parseVideoInfo(log)).toEqual({ duration: 6, width: 480, height: 270 });
    const rotated = 'Duration: 00:00:02.50, start\n  Stream #0:0(und): Video: h264 (High) (avc1 / 0x31637661), yuv420p, 1920x1080, 30 fps\n    Metadata:\n      rotate          : 90';
    expect(parseVideoInfo(rotated)).toEqual({ duration: 2.5, width: 1080, height: 1920 });
    expect(parseVideoInfo('input.mp4: Invalid data found when processing input')).toBeNull();
  });

  it('formats and reads times with tenths', () => {
    expect(formatTime(0)).toBe('0:00.0');
    expect(formatTime(5.24)).toBe('0:05.2');
    expect(formatTime(63)).toBe('1:03.0');
    expect(formatTime(59.97)).toBe('1:00.0');
    expect(parseTime('5')).toBe(5);
    expect(parseTime(' 2.2 ')).toBe(2.2);
    expect(parseTime('0:03.8')).toBe(3.8);
    expect(parseTime('1:03')).toBe(63);
    expect(parseTime('1:75')).toBeNaN();
    expect(parseTime('abc')).toBeNaN();
    expect(parseTime('')).toBeNaN();
  });

  it('names the download after the video and the start, without unsafe characters', () => {
    expect(gifFileName('clip.mp4', 2.2)).toBe('clip-2_2s.gif');
    expect(gifFileName('My holiday (1).MOV', 0)).toBe('My-holiday-1-0s.gif');
    expect(gifFileName('राहुल.mp4', 10)).toBe('राहुल-10s.gif');
    expect(gifFileName('../../.mp4', 1)).toBe('clip-1s.gif');
  });

  it('formats sizes', () => {
    expect(formatBytes(300)).toBe('1 KB');
    expect(formatBytes(860 * 1024)).toBe('860 KB');
    expect(formatBytes(6.6 * 1024 * 1024)).toBe('6.6 MB');
  });
});
