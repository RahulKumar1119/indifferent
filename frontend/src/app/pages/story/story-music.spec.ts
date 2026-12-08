import { HttpErrorResponse, HttpHeaders } from '@angular/common/http';
import {
  checkMusicFile,
  describeMusicUploadProblem,
  formatBytes,
  formatTrackLength,
  musicBlocker,
  musicChoiceOf,
  musicExtension,
  musicOff,
} from './story-music';

const MB = 1024 * 1024;
const limits = { maxUploadBytes: 25 * MB };

describe('story music helpers (#334)', () => {
  it('reads the three formats from the name, in any case, and nothing else', () => {
    expect(musicExtension('Song.MP3')).toBe('mp3');
    expect(musicExtension('a.b.m4a')).toBe('m4a');
    expect(musicExtension('take.wav')).toBe('wav');
    expect(musicExtension('clip.mp4')).toBe('');
    expect(musicExtension('mp3')).toBe('');
    expect(musicExtension('track.flac')).toBe('');
  });

  it('refuses a file before upload when its format, emptiness or size is wrong, at the exact limit too', () => {
    expect(checkMusicFile({ name: 'a.mp3', size: 25 * MB }, limits)).toBe('');
    expect(checkMusicFile({ name: 'a.mp3', size: 25 * MB + 1 }, limits)).toBe('That file is larger than 25 MB. Choose a smaller file.');
    expect(checkMusicFile({ name: 'a.mp3', size: 0 }, limits)).toBe('That file is empty. Choose another.');
    expect(checkMusicFile({ name: 'a.ogg', size: 10 }, limits)).toBe('Choose an MP3, M4A or WAV file.');
  });

  it('writes sizes and lengths a person reads', () => {
    expect(formatBytes(25 * MB)).toBe('25 MB');
    expect(formatBytes(3.44 * MB)).toBe('3.4 MB');
    expect(formatBytes(820 * 1024)).toBe('820 KB');
    expect(formatTrackLength(65)).toBe('1:05');
    expect(formatTrackLength(9.6)).toBe('0:10');
  });

  it('sends no music when off, while uploading, or with nothing chosen', () => {
    expect(musicChoiceOf(null)).toBeNull();
    expect(musicChoiceOf(musicOff(0.25))).toBeNull();
    expect(musicChoiceOf({ mode: 'upload', volume: 0.25, busy: false })).toBeNull();
    expect(musicChoiceOf({ mode: 'upload', volume: 0.25, busy: true, upload: { key: 'k', name: 'n', size: 1 } })).toBeNull();
    expect(musicChoiceOf({ mode: 'library', volume: 0.25, busy: false })).toBeNull();
    // Switching to Off keeps the file in the state, and sends nothing.
    expect(musicChoiceOf({ mode: 'off', volume: 0.25, busy: false, upload: { key: 'k', name: 'n', size: 1 }, trackId: 't' })).toBeNull();
  });

  it('sends the chosen source only, never the file name, with the volume kept above 0 and at most 1', () => {
    const upload = { key: 'storyvideo-music/u/1.mp3', name: 'My song.mp3', size: 9 };
    expect(musicChoiceOf({ mode: 'upload', volume: 0.4, busy: false, upload, trackId: 'calm' })).toEqual({
      source: 'upload',
      key: 'storyvideo-music/u/1.mp3',
      volume: 0.4,
    });
    expect(musicChoiceOf({ mode: 'library', volume: 3, busy: false, upload, trackId: 'calm' })).toEqual({ source: 'library', id: 'calm', volume: 1 });
    expect(musicChoiceOf({ mode: 'library', volume: 0, busy: false, trackId: 'calm' })!.volume).toBe(0.05);
  });

  it('holds the video back while music is half chosen, and says why', () => {
    expect(musicBlocker(null)).toBe('');
    expect(musicBlocker(musicOff(0.25))).toBe('');
    expect(musicBlocker({ mode: 'upload', volume: 0.25, busy: true })).toBe('Wait for the music to finish uploading.');
    expect(musicBlocker({ mode: 'upload', volume: 0.25, busy: false })).toBe('Choose a music file, or turn music off.');
    expect(musicBlocker({ mode: 'library', volume: 0.25, busy: false })).toBe('Choose a track, or turn music off.');
    expect(musicBlocker({ mode: 'library', volume: 0.25, busy: false, trackId: 'calm' })).toBe('');
  });

  describe('a failed upload', () => {
    const err = (status: number, body: unknown = null, headers?: HttpHeaders) => new HttpErrorResponse({ status, error: body, headers });

    it('names the daily limit and when it resets', () => {
      const m = describeMusicUploadProblem(err(429, { code: 'QUOTA_EXCEEDED', details: { retryAfter: 7200 } }), 20);
      expect(m).toContain('You have uploaded 20 music files today, which is the limit.');
      expect(m).toContain('Try again in 2 hours');
      expect(describeMusicUploadProblem(err(429), 20)).toContain('Try again tomorrow.');
    });

    it("uses the API's own sentence for a format or size it refused", () => {
      expect(describeMusicUploadProblem(err(400, { code: 'MUSIC_FORMAT', message: 'The music must be an MP3, M4A or WAV file' }), 20)).toBe(
        'The music must be an MP3, M4A or WAV file',
      );
      expect(describeMusicUploadProblem(err(413, { code: 'MUSIC_TOO_LARGE', message: 'Too big.' }), 20)).toBe('Too big.');
    });

    it('tells offline, a refused PUT and switched off apart from other failures', () => {
      expect(describeMusicUploadProblem(err(0), 20)).toContain('Check your connection');
      expect(describeMusicUploadProblem(err(403), 20)).toBe('The upload link expired. Choose the file again.');
      expect(describeMusicUploadProblem(err(503, { code: 'UNAVAILABLE' }), 20)).toBe('Music uploads are not switched on yet.');
      expect(describeMusicUploadProblem(err(500), 20)).toBe('The upload did not finish. Try again.');
      expect(describeMusicUploadProblem(new Error('x'), 20)).toBe('The upload did not finish. Try again.');
    });
  });
});
