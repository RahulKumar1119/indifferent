// Package music describes the background music a video may carry (#334) and
// where it comes from, without depending on any one source: a user's own
// upload, or a curated catalog a provider permits us to offer.
//
// A catalog track is offered to ordinary users only when the provider's terms
// allow distributing it through a platform like this one (PlatformUse), and it
// never is when they do not. Such a track is still available to an admin for
// internal testing, clearly marked, so the pipeline can be exercised while the
// licensing position is unresolved.
package music

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

const (
	// MaxUploadBytes is the largest music file a user may upload (25 MB).
	MaxUploadBytes int64 = 25 << 20
	// DailyUploads is how many music files one user may upload in a UTC day.
	DailyUploads int64 = 20
	// MinSeconds is the shortest track that can sit under a video.
	MinSeconds = 1.0
	// DefaultVolume is the bed's level when the person has not moved the slider.
	DefaultVolume = 0.25
	// UploadPrefix is where the music files users upload are kept until the
	// bucket's lifecycle rule removes them after 7 days. It does not overlap
	// the story video prefixes: once a track is attached, a copy is made under
	// the job's own prefix, and that copy is what the render uses.
	UploadPrefix = "storyvideo-music/"
	// NotApproved marks a track an ordinary user may never be offered.
	NotApproved = "NOT APPROVED FOR USER DISTRIBUTION"
	// SourceUpload and SourceLibrary are the choices a job can record.
	SourceUpload  = "upload"
	SourceLibrary = "library"
)

// Formats maps the content types an upload may declare to the extension of
// the key it is stored under. The extension decides the key, never the user's
// file name.
var Formats = map[string]string{
	"audio/mpeg":  "mp3",
	"audio/mp3":   "mp3",
	"audio/mp4":   "m4a",
	"audio/x-m4a": "m4a",
	"audio/m4a":   "m4a",
	"audio/wav":   "wav",
	"audio/x-wav": "wav",
	"audio/wave":  "wav",
}

// ContentTypes lists what the page may offer, for the limits endpoint.
var ContentTypes = []string{"audio/mpeg", "audio/mp4", "audio/wav"}

// ExtensionFor returns the extension a content type is stored as. The file
// name is a fallback only: browsers do not all give an MP3 the same type, and
// it never reaches the key.
func ExtensionFor(contentType, name string) (string, bool) {
	ct := strings.ToLower(strings.TrimSpace(strings.SplitN(contentType, ";", 2)[0]))
	if ext, ok := Formats[ct]; ok {
		return ext, true
	}
	// A type the browser does give is trusted over the name; an unknown one is
	// refused rather than waved through because the name looks right.
	if ct != "" && ct != "application/octet-stream" && ct != "binary/octet-stream" {
		return "", false
	}
	if i := strings.LastIndex(name, "."); i >= 0 {
		switch strings.ToLower(name[i+1:]) {
		case "mp3":
			return "mp3", true
		case "m4a", "mp4":
			return "m4a", true
		case "wav":
			return "wav", true
		}
	}
	return "", false
}

// UploadKey is a user's upload key: a server-generated id under their own
// prefix. The user's file name is never part of it.
func UploadKey(userID, id, ext string) string {
	return UploadPrefix + userID + "/" + id + "." + ext
}

// KeyBelongsTo reports whether key is one of the user's own upload keys, of a
// format this package accepts. It is how a start request proves the music it
// names is theirs: no user id can name another's files.
func KeyBelongsTo(userID, key string) bool {
	prefix := UploadPrefix + userID + "/"
	if !strings.HasPrefix(key, prefix) {
		return false
	}
	rest := strings.TrimPrefix(key, prefix)
	i := strings.LastIndex(rest, ".")
	if i <= 0 || strings.Contains(rest[:i], "/") {
		return false
	}
	if !idRe.MatchString(rest[:i]) {
		return false
	}
	ext := strings.ToLower(rest[i+1:])
	for _, ok := range Formats {
		if ok == ext {
			return true
		}
	}
	return false
}

// ValidVolume reports whether a requested volume is usable: above silence and
// at most full. Turning music off is the way to have none.
func ValidVolume(v float64) bool {
	return v > 0 && v <= 1
}

// CodecAllowed reports whether an audio stream is one of the formats an upload
// may be: the extension the client declared, and what ffprobe actually found.
func CodecAllowed(ext, codec string) bool {
	switch ext {
	case "mp3":
		return codec == "mp3"
	case "m4a":
		return codec == "aac" || codec == "alac"
	case "wav":
		return strings.HasPrefix(codec, "pcm_")
	}
	return false
}

// Track is one piece of music in a provider's catalog. Key is where the file
// is in our bucket, and it never comes from a user.
type Track struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	Artist      string  `json:"artist,omitempty"`
	Mood        string  `json:"mood,omitempty"`
	Key         string  `json:"key"`
	Seconds     float64 `json:"seconds"`
	SourceURL   string  `json:"sourceUrl"`
	License     string  `json:"license"`
	Attribution string  `json:"attribution"`
	// PlatformUse is true only when the provider's terms allow distributing the
	// track through a platform like this one. False keeps it away from ordinary
	// users while the licensing position is unresolved.
	PlatformUse bool `json:"platformUse"`
}

// Catalog is one provider's tracks. Provider names the source ("pixabay" today)
// and must match MUSIC_LIBRARY_PROVIDER.
type Catalog struct {
	Provider string  `json:"provider"`
	Tracks   []Track `json:"tracks"`
}

var idRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// ParseCatalog reads a provider's manifest. Every track must say where it came
// from, what its licence is, how it is credited and whether it may be
// distributed through a platform, so a track cannot be shipped without a
// licence record.
func ParseCatalog(data []byte) (Catalog, error) {
	var c Catalog
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return Catalog{}, fmt.Errorf("read the catalog: %w", err)
	}
	if strings.TrimSpace(c.Provider) == "" {
		return Catalog{}, fmt.Errorf("catalog has no provider")
	}
	seen := map[string]bool{}
	for i, t := range c.Tracks {
		if !idRe.MatchString(t.ID) {
			return Catalog{}, fmt.Errorf("track %d: id %q must be lower-case letters, digits and hyphens", i+1, t.ID)
		}
		if seen[t.ID] {
			return Catalog{}, fmt.Errorf("track %d: duplicate id %q", i+1, t.ID)
		}
		seen[t.ID] = true
		if strings.TrimSpace(t.Title) == "" {
			return Catalog{}, fmt.Errorf("track %q: no title", t.ID)
		}
		if err := validKey(t.Key); err != nil {
			return Catalog{}, fmt.Errorf("track %q: %w", t.ID, err)
		}
		ext := t.Key[strings.LastIndex(t.Key, ".")+1:]
		if _, ok := Formats[ContentTypeFor(ext)]; !ok {
			return Catalog{}, fmt.Errorf("track %q: key %q is not an MP3, M4A or WAV file", t.ID, t.Key)
		}
		if !(t.Seconds >= MinSeconds) {
			return Catalog{}, fmt.Errorf("track %q: length %v is under %.0f second", t.ID, t.Seconds, MinSeconds)
		}
		if strings.TrimSpace(t.License) == "" || strings.TrimSpace(t.SourceURL) == "" {
			return Catalog{}, fmt.Errorf("track %q: the licence and its source page must be recorded", t.ID)
		}
		if strings.TrimSpace(t.Attribution) == "" {
			return Catalog{}, fmt.Errorf("track %q: no attribution text", t.ID)
		}
	}
	return c, nil
}

func validKey(key string) error {
	if key == "" || strings.HasPrefix(key, "-") || strings.Contains(key, "..") || strings.HasPrefix(key, "/") {
		return fmt.Errorf("key %q must be a plain relative path", key)
	}
	for _, r := range key {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-/", r)) {
			return fmt.Errorf("key %q has a character outside letters, digits and ._-/", key)
		}
	}
	return nil
}

// For returns the tracks a user may be offered: every track for an admin, and
// only platform-distributable tracks for anyone else.
func (c Catalog) For(admin bool) []Track {
	out := make([]Track, 0, len(c.Tracks))
	for _, t := range c.Tracks {
		if t.PlatformUse || admin {
			out = append(out, t)
		}
	}
	return out
}

// Find looks up a track the user may use by id.
func (c Catalog) Find(id string, admin bool) (Track, bool) {
	for _, t := range c.Tracks {
		if t.ID == id && (t.PlatformUse || admin) {
			return t, true
		}
	}
	return Track{}, false
}

// Warning is the label an admin sees for a track that may not be distributed
// to users; it is empty for a track that may.
func (t Track) Warning() string {
	if t.PlatformUse {
		return ""
	}
	return NotApproved
}

// ContentTypeFor is the content type an upload of extension ext is signed
// with, so the file stored is the type that was checked.
func ContentTypeFor(ext string) string {
	switch ext {
	case "mp3":
		return "audio/mpeg"
	case "m4a":
		return "audio/mp4"
	case "wav":
		return "audio/wav"
	}
	return "application/octet-stream"
}
