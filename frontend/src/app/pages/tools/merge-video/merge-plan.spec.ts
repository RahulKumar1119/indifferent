import {
  Probe,
  buildConvert,
  buildFastJoin,
  canFastJoin,
  effectiveCrossfade,
  limitMessage,
  moveItem,
  outputSeconds,
  outputSize,
  parseProbe,
  parseProbes,
  parseProgressSeconds,
  PlanClip,
} from './merge-plan';

const LOG = `Input #0, mov,mp4,m4a,3gp,3g2,mj2, from 'in0.mp4':
  Duration: 00:00:03.00, start: 0.000000, bitrate: 200 kb/s
    Stream #0:0(und): Video: h264 (High) (avc1 / 0x31637661), yuv420p(progressive), 1920x1080 [SAR 1:1 DAR 16:9], 190 kb/s, 29.97 fps, 29.97 tbr, 30k tbn (default)
    Stream #0:1(und): Audio: aac (LC) (mp4a / 0x6d703461), 44100 Hz, stereo, fltp, 128 kb/s (default)`;

const video = (over: Partial<Probe['video'] & object> = {}): Probe => ({
  video: { codec: 'h264', width: 1920, height: 1080, fps: 30, ...over },
  audio: { codec: 'aac', rate: 44100, channels: 'stereo' },
  rotated: false,
});

const clip = (over: Partial<PlanClip> = {}): PlanClip => ({ kind: 'video', inputName: 'in0.mp4', duration: 4, width: 1920, height: 1080, hasAudio: true, ...over });

describe('merge plan: limits and sizes', () => {
  it('shortens the output by one crossfade per join', () => {
    expect(outputSeconds([4, 4, 4], 0)).toBe(12);
    expect(outputSeconds([4, 4, 4], 0.5)).toBe(11);
    expect(outputSeconds([], 0.5)).toBe(0);
  });

  it('never lets a crossfade pass half of the shortest clip', () => {
    expect(effectiveCrossfade([4, 0.6], 0.5)).toBeCloseTo(0.3);
    expect(effectiveCrossfade([4], 0.5)).toBe(0);
  });

  it('names the limit that was reached', () => {
    expect(limitMessage({ count: 5, totalBytes: 1, seconds: 10 })).toBe('');
    expect(limitMessage({ count: 21, totalBytes: 1, seconds: 10 })).toContain('20 files');
    expect(limitMessage({ count: 2, totalBytes: 501 * 1024 * 1024, seconds: 10 })).toContain('500 MB');
    expect(limitMessage({ count: 2, totalBytes: 1, seconds: 601 })).toContain('10 minutes');
    expect(limitMessage({ count: 20, totalBytes: 500 * 1024 * 1024, seconds: 600 })).toBe('');
  });

  it('uses the resolution as the short side', () => {
    expect(outputSize('16:9', 1080, null)).toEqual({ width: 1920, height: 1080 });
    expect(outputSize('9:16', 720, null)).toEqual({ width: 720, height: 1280 });
    expect(outputSize('1:1', 1080, null)).toEqual({ width: 1080, height: 1080 });
    expect(outputSize('4:5', 1080, null)).toEqual({ width: 1080, height: 1350 });
  });

  it('follows the first clip for the original shape, with even sizes', () => {
    expect(outputSize('original', 720, { width: 1080, height: 1920 })).toEqual({ width: 720, height: 1280 });
    expect(outputSize('original', 1080, { width: 1001, height: 1001 })).toEqual({ width: 1080, height: 1080 });
  });
});

describe('merge plan: probing and the fast join', () => {
  it('reads the streams', () => {
    const p = parseProbe(LOG);
    expect(p.video).toEqual({ codec: 'h264', width: 1920, height: 1080, fps: 29.97 });
    expect(p.audio).toEqual({ codec: 'aac', rate: 44100, channels: 'stereo' });
    expect(p.rotated).toBeFalse();
  });

  it('reports no audio and a rotation', () => {
    const p = parseProbe(LOG.split('\n').slice(0, 3).join('\n') + '\n    Side data:\n      displaymatrix: rotation of -90.00 degrees');
    expect(p.audio).toBeNull();
    expect(p.rotated).toBeTrue();
  });

  it('splits a log with several inputs into one probe each', () => {
    const second = LOG.replace('Input #0', 'Input #1').replace(/Stream #0/g, 'Stream #1').replace('1920x1080', '720x1280').split('\n').slice(0, 3).join('\n');
    const probes = parseProbes(LOG + '\n' + second + '\nAt least one output file must be specified', 2);
    expect(probes.length).toBe(2);
    expect(probes[0].video?.width).toBe(1920);
    expect(probes[0].audio).not.toBeNull();
    expect(probes[1].video?.width).toBe(720);
    expect(probes[1].audio).toBeNull();
  });

  const kinds = (n: number): Array<'video' | 'image'> => Array(n).fill('video');
  const plain = { shape: 'original' as const, crossfade: 0, music: false };

  it('joins matching clips without re-encoding', () => {
    expect(canFastJoin([video(), video()], kinds(2), plain)).toBeTrue();
  });

  it('re-encodes when anything differs or is asked for', () => {
    expect(canFastJoin([video(), video({ width: 1280, height: 720 })], kinds(2), plain)).toBeFalse();
    expect(canFastJoin([video(), video({ fps: 25 })], kinds(2), plain)).toBeFalse();
    expect(canFastJoin([video(), video({ codec: 'vp9' })], kinds(2), plain)).toBeFalse();
    expect(canFastJoin([video(), { ...video(), audio: null }], kinds(2), plain)).toBeFalse();
    expect(canFastJoin([video(), { ...video(), rotated: true }], kinds(2), plain)).toBeFalse();
    expect(canFastJoin([video(), video()], ['video', 'image'], plain)).toBeFalse();
    expect(canFastJoin([video(), video()], kinds(2), { ...plain, shape: '9:16' })).toBeFalse();
    expect(canFastJoin([video(), video()], kinds(2), { ...plain, crossfade: 0.5 })).toBeFalse();
    expect(canFastJoin([video(), video()], kinds(2), { ...plain, music: true })).toBeFalse();
    expect(canFastJoin([video()], kinds(1), plain)).toBeFalse();
  });

  it('writes a concat list that copies the streams', () => {
    const fast = buildFastJoin(['in0.mp4', 'in1.mp4']);
    expect(fast.list).toBe("file 'in0.mp4'\nfile 'in1.mp4'\n");
    expect(fast.args).toContain('copy');
  });
});

describe('merge plan: the re-encode', () => {
  const opts = { shape: '9:16' as const, fit: 'blur' as const, resolution: 720 as const, crossfade: 0, music: null };

  it('joins with concat and sizes the output', () => {
    const r = buildConvert([clip(), clip({ kind: 'image', inputName: 'in1.png', duration: 3, hasAudio: false })], opts);
    expect(r.width).toBe(720);
    expect(r.height).toBe(1280);
    expect(r.seconds).toBe(7);
    const graph = r.args[r.args.indexOf('-filter_complex') + 1];
    expect(graph).toContain('concat=n=2:v=1:a=1');
    expect(graph).toContain('anullsrc');
    expect(r.args.slice(0, 8)).toEqual(['-i', 'in0.mp4', '-loop', '1', '-framerate', '30', '-t', '3']);
    expect(r.args[r.args.length - 1]).toBe('out.mp4');
  });

  it('offsets each crossfade by the time already played', () => {
    const r = buildConvert([clip(), clip({ inputName: 'in1.mp4' }), clip({ inputName: 'in2.mp4' })], { ...opts, crossfade: 0.5 });
    const graph = r.args[r.args.indexOf('-filter_complex') + 1];
    expect(graph).toContain('xfade=transition=fade:duration=0.5:offset=3.5');
    expect(graph).toContain('offset=7');
    expect(graph).toContain('acrossfade=d=0.5');
    expect(r.seconds).toBe(11);
  });

  it('uses each fit', () => {
    const graphOf = (fit: 'blur' | 'bars' | 'crop'): string => {
      const r = buildConvert([clip()], { ...opts, fit });
      return r.args[r.args.indexOf('-filter_complex') + 1];
    };
    expect(graphOf('blur')).toContain('boxblur');
    expect(graphOf('bars')).toContain('pad=720:1280');
    expect(graphOf('crop')).toContain('crop=720:1280');
    expect(graphOf('crop')).not.toContain('boxblur');
  });

  it('loops the music, fades it out at the end and mixes it with the clips', () => {
    const r = buildConvert([clip()], { ...opts, music: { inputName: 'music.mp3', volume: 0.5, keepClipSound: true } });
    const graph = r.args[r.args.indexOf('-filter_complex') + 1];
    expect(r.args).toContain('-stream_loop');
    expect(graph).toContain('volume=0.5,afade=t=out:st=3:d=1');
    expect(graph).toContain('amix=inputs=2');
  });

  it('drops the clips\' sound when the music replaces it', () => {
    const r = buildConvert([clip(), clip({ inputName: 'in1.mp4' })], { ...opts, music: { inputName: 'music.mp3', volume: 1, keepClipSound: false } });
    const graph = r.args[r.args.indexOf('-filter_complex') + 1];
    expect(graph).not.toContain('[a0]');
    expect(graph).not.toContain('amix');
    expect(graph).toContain('concat=n=2:v=1:a=0[vj]');
    expect(r.args[r.args.indexOf('-map') + 3]).toBe('[mu]');
  });

  it('refuses an empty list', () => {
    expect(() => buildConvert([], opts)).toThrow();
  });
});

describe('merge plan: small helpers', () => {
  it('reads progress lines', () => {
    expect(parseProgressSeconds('frame=  100 fps=25 q=28.0 size=1kB time=00:01:02.50 bitrate=')).toBe(62.5);
    expect(parseProgressSeconds('nothing here')).toBeNull();
  });

  it('moves items without changing the original list', () => {
    const list = ['a', 'b', 'c'];
    expect(moveItem(list, 0, 2)).toEqual(['b', 'c', 'a']);
    expect(list).toEqual(['a', 'b', 'c']);
    expect(moveItem(list, 0, 3)).toBe(list);
    expect(moveItem(list, -1, 1)).toBe(list);
  });
});
