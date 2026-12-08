package music

import (
	"strings"
	"testing"
)

func goodCatalog() string {
	return `{
	  "provider": "pixabay",
	  "tracks": [
	    {"id":"gentle-piano","title":"Gentle Piano","artist":"A","mood":"Calm","key":"library/pixabay/gentle-piano.mp3","seconds":123.4,"sourceUrl":"https://pixabay.com/music/gentle-piano-1/","license":"Pixabay Content License","attribution":"Gentle Piano by A (Pixabay)","platformUse":false},
	    {"id":"ours","title":"Ours","key":"library/ours/one.mp3","seconds":60,"sourceUrl":"https://example.com/one","license":"ours","attribution":"Ours","platformUse":true}
	  ]
	}`
}

func TestExtensionFor_ContentTypeFirstThenTheFileName(t *testing.T) {
	for in, want := range map[string]string{
		"audio/mpeg": "mp3", "audio/mp3": "mp3", "audio/mp4": "m4a", "audio/x-m4a": "m4a", "audio/m4a": "m4a", "audio/wav": "wav", "audio/x-wav": "wav", "audio/wave": "wav",
		"AUDIO/MPEG": "mp3", "audio/mpeg; codecs=mp3": "mp3",
	} {
		got, ok := ExtensionFor(in, "x")
		if !ok || got != want {
			t.Errorf("ExtensionFor(%q) = %q, %v, want %q", in, got, ok, want)
		}
	}
	// A browser that reports nothing (or a generic type) still lets a known extension through.
	for name, want := range map[string]string{"a.mp3": "mp3", "A.M4A": "m4a", "a.mp4": "m4a", "a.wav": "wav"} {
		if got, ok := ExtensionFor("application/octet-stream", name); !ok || got != want {
			t.Errorf("ExtensionFor(%q) = %q, %v", name, got, ok)
		}
	}
	for _, bad := range [][2]string{{"application/pdf", "a.pdf"}, {"video/mp4", "a.mp4"}, {"audio/ogg", "a.ogg"}, {"application/octet-stream", ""}, {"application/octet-stream", "a.exe"}} {
		if _, ok := ExtensionFor(bad[0], bad[1]); ok {
			t.Errorf("ExtensionFor%v was accepted", bad)
		}
	}
}

func TestKeyBelongsTo_OnlyTheUsersOwnUploadedFiles(t *testing.T) {
	u := "user-1"
	good := []string{
		UploadKey(u, "abc", "mp3"),
		UploadKey(u, "abc", "m4a"),
		UploadKey(u, "abc", "wav"),
	}
	for _, k := range good {
		if !KeyBelongsTo(u, k) {
			t.Errorf("%s is not accepted", k)
		}
	}
	bad := []string{
		UploadKey("someone-else", "abc", "mp3"),
		"storyvideo-music/" + u + "/sub/abc.mp3",
		"storyvideo-music/" + u + "/abc.ogg",
		"storyvideo-music/" + u + "/abc.mp3.exe",
		"storyvideo/" + u + "/job/music.mp3",
		UploadPrefix + u + "/../other/abc.mp3",
		UploadPrefix + u + "/.mp3",
	}
	for _, k := range bad {
		if KeyBelongsTo(u, k) {
			t.Errorf("%s was accepted", k)
		}
	}
}

func TestValidVolume(t *testing.T) {
	for v, ok := range map[float64]bool{0.25: true, 0.001: true, 1: true, 0: false, -0.1: false, 1.01: false} {
		if ValidVolume(v) != ok {
			t.Errorf("ValidVolume(%v) = %v", v, ValidVolume(v))
		}
	}
}

func TestCodecAllowed(t *testing.T) {
	for _, ok := range [][2]string{{"mp3", "mp3"}, {"m4a", "aac"}, {"m4a", "alac"}, {"wav", "pcm_s16le"}, {"wav", "pcm_f32le"}} {
		if !CodecAllowed(ok[0], ok[1]) {
			t.Errorf("%s %s should be allowed", ok[0], ok[1])
		}
	}
	for _, no := range [][2]string{{"mp3", "aac"}, {"m4a", "mp3"}, {"wav", "mp3"}, {"wav", "aac"}, {"ogg", "opus"}, {"mp3", ""}} {
		if CodecAllowed(no[0], no[1]) {
			t.Errorf("%s %s should not be allowed", no[0], no[1])
		}
	}
}

func TestParseCatalog_NeedsACompleteLicenceRecord(t *testing.T) {
	c, err := ParseCatalog([]byte(goodCatalog()))
	if err != nil {
		t.Fatal(err)
	}
	if c.Provider != "pixabay" || len(c.Tracks) != 2 {
		t.Fatalf("catalog %+v", c)
	}
	bad := map[string]string{
		"no provider":   strings.Replace(goodCatalog(), `"provider": "pixabay"`, `"provider": ""`, 1),
		"bad id":        strings.Replace(goodCatalog(), `"gentle-piano"`, `"Gentle Piano!"`, 1),
		"duplicate id":  strings.Replace(goodCatalog(), `"id":"ours"`, `"id":"gentle-piano"`, 1),
		"no title":      strings.Replace(goodCatalog(), `"title":"Gentle Piano"`, `"title":""`, 1),
		"no key":        strings.Replace(goodCatalog(), `"library/pixabay/gentle-piano.mp3"`, `"../x.mp3"`, 1),
		"bad extension": strings.Replace(goodCatalog(), `"library/pixabay/gentle-piano.mp3"`, `"library/x.ogg"`, 1),
		"too short":     strings.Replace(goodCatalog(), `"seconds":123.4`, `"seconds":0.5`, 1),
		"no licence":    strings.Replace(goodCatalog(), `"license":"Pixabay Content License"`, `"license":""`, 1),
		"no source":     strings.Replace(goodCatalog(), `"sourceUrl":"https://pixabay.com/music/gentle-piano-1/"`, `"sourceUrl":""`, 1),
		"no credit":     strings.Replace(goodCatalog(), `"attribution":"Gentle Piano by A (Pixabay)"`, `"attribution":""`, 1),
		"invalid json":  `{`,
		"unknown field": strings.Replace(goodCatalog(), `"provider": "pixabay"`, `"provider": "pixabay", "x":1`, 1),
	}
	for name, in := range bad {
		if _, err := ParseCatalog([]byte(in)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestCatalog_OrdinaryUsersNeverSeeAPlatformRestrictedTrack(t *testing.T) {
	c, err := ParseCatalog([]byte(goodCatalog()))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.For(false); len(got) != 1 || got[0].ID != "ours" {
		t.Fatalf("an ordinary user sees %+v", got)
	}
	if _, ok := c.Find("gentle-piano", false); ok {
		t.Error("an ordinary user can use the restricted track")
	}
	admin := c.For(true)
	if len(admin) != 2 {
		t.Fatalf("an admin sees %d tracks", len(admin))
	}
	if _, ok := c.Find("gentle-piano", true); !ok {
		t.Error("an admin cannot use the restricted track in a test")
	}
	if admin[0].Warning() != NotApproved || admin[1].Warning() != "" {
		t.Errorf("warnings: %q, %q", admin[0].Warning(), admin[1].Warning())
	}
}
