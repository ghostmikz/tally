package main

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

type MediaFile struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Title string `json:"title"`
}

type Playlist struct {
	Name   string   `json:"name"`
	Tracks []string `json:"tracks"`
}

type Deck struct {
	Name   string   `json:"name"`
	Source string   `json:"source"`
	Slides []string `json:"slides"`
}

type Library struct {
	Music     []MediaFile `json:"music"`
	Playlists []Playlist  `json:"playlists"`
	Videos    []MediaFile `json:"videos"`
	Images    []MediaFile `json:"images"`
	Sounds    []MediaFile `json:"sounds"`
	Decks     []Deck      `json:"decks"`
	Notes     []string    `json:"notes"`
	Version   int64       `json:"version"`
}

var (
	libMu    sync.RWMutex
	lib      Library
	known    = map[string]bool{}
	scanMu   sync.Mutex
	convertD = ".converted"
)

var exts = map[string]string{
	".mp3": "audio", ".m4a": "audio", ".aac": "audio", ".wav": "audio", ".ogg": "audio", ".oga": "audio", ".opus": "audio", ".flac": "audio", ".weba": "audio",
	".mp4": "video", ".m4v": "video", ".webm": "video", ".mov": "video", ".ogv": "video", ".mkv": "video",
	".jpg": "image", ".jpeg": "image", ".png": "image", ".gif": "image", ".webp": "image", ".bmp": "image", ".avif": "image", ".svg": "image",
}

func kindOf(p string) string {
	k := exts[strings.ToLower(path.Ext(p))]
	if strings.HasPrefix(p, "slides/") && k == "image" {
		return "slide"
	}
	return k
}

func libHas(p string) bool {
	libMu.RLock()
	defer libMu.RUnlock()
	return known[p]
}

func libPlaylist(name string) ([]string, bool) {
	libMu.RLock()
	defer libMu.RUnlock()
	for _, p := range lib.Playlists {
		if p.Name == name {
			return p.Tracks, true
		}
	}
	out := make([]string, len(lib.Music))
	for i, m := range lib.Music {
		out[i] = m.Path
	}
	return out, false
}

func libMusic() []string {
	libMu.RLock()
	defer libMu.RUnlock()
	out := make([]string, len(lib.Music))
	for i, m := range lib.Music {
		out[i] = m.Path
	}
	return out
}

func libDeck(name string) []string {
	libMu.RLock()
	defer libMu.RUnlock()
	for _, d := range lib.Decks {
		if d.Name == name {
			return d.Slides
		}
	}
	return nil
}

func libDecks() []string {
	libMu.RLock()
	defer libMu.RUnlock()
	var out []string
	for _, d := range lib.Decks {
		out = append(out, d.Name)
	}
	return out
}

func handleLibrary(w http.ResponseWriter, r *http.Request) {
	if !authorized(r) {
		http.Error(w, "wrong code", 401)
		return
	}
	libMu.RLock()
	defer libMu.RUnlock()
	writeJSON(w, lib)
}

func setStatus(s string) {
	mu.Lock()
	st.Status = s
	pushStateLocked()
	mu.Unlock()
}

func walkFiles(dir, prefix, want string) []MediaFile {
	var out []MediaFile
	root := filepath.Join(mediaDir, dir)
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") && p != root {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		k := exts[strings.ToLower(filepath.Ext(p))]
		if k == "" || (want != "" && k != want) {
			return nil
		}
		rel, _ := filepath.Rel(mediaDir, p)
		rel = filepath.ToSlash(rel)
		name := strings.TrimSuffix(d.Name(), filepath.Ext(d.Name()))
		if sub := filepath.ToSlash(filepath.Dir(strings.TrimPrefix(rel, prefix+"/"))); sub != "." {
			name = sub + " / " + name
		}
		out = append(out, MediaFile{Path: rel, Name: name, Title: strings.TrimSuffix(d.Name(), filepath.Ext(d.Name()))})
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return natLess(out[i].Path, out[j].Path) })
	return out
}

func imagesIn(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if exts[strings.ToLower(filepath.Ext(e.Name()))] == "image" {
			rel, _ := filepath.Rel(mediaDir, filepath.Join(dir, e.Name()))
			out = append(out, filepath.ToSlash(rel))
		}
	}
	sort.Slice(out, func(i, j int) bool { return natLess(out[i], out[j]) })
	return out
}

func scanLibrary(convert bool) {
	scanMu.Lock()
	defer scanMu.Unlock()
	toConvert := rescan()
	restoreSession()
	if !convert || len(toConvert) == 0 {
		return
	}
	slidesDir := filepath.Join(mediaDir, "slides")
	lastConvertNotes = nil
	for i, f := range toConvert {
		setStatus(fmt.Sprintf("Turning %s into slides (%d of %d)...", filepath.Base(f), i+1, len(toConvert)))
		if err := convertDeck(f, filepath.Join(slidesDir, convertD, filepath.Base(f))); err != nil {
			lastConvertNotes = append(lastConvertNotes, filepath.Base(f)+": "+err.Error())
			fmt.Println("  Slides:", filepath.Base(f)+":", err)
		} else {
			fmt.Println("  Slides ready:", filepath.Base(f))
		}
	}
	setStatus("")
	rescan()
	restoreSession()
}

func rescan() []string {
	var l Library
	l.Music = walkFiles("music", "music", "audio")
	l.Playlists = playlistsFrom(l.Music)
	l.Videos = walkFiles("videos", "videos", "video")
	l.Images = walkFiles("images", "images", "image")
	l.Sounds = walkFiles("sounds", "sounds", "audio")

	slidesDir := filepath.Join(mediaDir, "slides")
	var toConvert []string
	if loose := imagesIn(slidesDir); len(loose) > 0 {
		l.Decks = append(l.Decks, Deck{Name: "Slides", Source: "images", Slides: loose})
	}
	entries, _ := os.ReadDir(slidesDir)
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "~$") {
			continue
		}
		full := filepath.Join(slidesDir, name)
		if e.IsDir() {
			if s := imagesIn(full); len(s) > 0 {
				l.Decks = append(l.Decks, Deck{Name: name, Source: "folder", Slides: s})
			}
			continue
		}
		ext := strings.ToLower(filepath.Ext(name))
		if ext != ".pptx" && ext != ".ppt" && ext != ".pptm" && ext != ".odp" && ext != ".pdf" {
			continue
		}
		out := filepath.Join(slidesDir, convertD, name)
		info, _ := e.Info()
		done, _ := os.Stat(filepath.Join(out, ".done"))
		if done != nil && info != nil && !done.ModTime().Before(info.ModTime()) {
			if s := imagesIn(out); len(s) > 0 {
				l.Decks = append(l.Decks, Deck{Name: strings.TrimSuffix(name, filepath.Ext(name)), Source: "pptx", Slides: s})
				continue
			}
		}
		toConvert = append(toConvert, full)
	}
	sort.Slice(l.Decks, func(i, j int) bool { return natLess(l.Decks[i].Name, l.Decks[j].Name) })
	seenDeck := map[string]int{}
	for i := range l.Decks {
		seenDeck[l.Decks[i].Name]++
		if n := seenDeck[l.Decks[i].Name]; n > 1 {
			l.Decks[i].Name = fmt.Sprintf("%s (%d)", l.Decks[i].Name, n)
		}
	}

	k := map[string]bool{}
	for _, group := range [][]MediaFile{l.Music, l.Videos, l.Images, l.Sounds} {
		for _, f := range group {
			k[f.Path] = true
		}
	}
	for _, d := range l.Decks {
		for _, s := range d.Slides {
			k[s] = true
		}
	}

	l.Notes = append(append([]string(nil), lastConvertNotes...), unsupportedNotes()...)
	if l.Music == nil {
		l.Music = []MediaFile{}
	}
	if l.Videos == nil {
		l.Videos = []MediaFile{}
	}
	if l.Images == nil {
		l.Images = []MediaFile{}
	}
	if l.Sounds == nil {
		l.Sounds = []MediaFile{}
	}
	if l.Decks == nil {
		l.Decks = []Deck{}
	}
	if l.Playlists == nil {
		l.Playlists = []Playlist{}
	}
	if l.Notes == nil {
		l.Notes = []string{}
	}
	l.Version = time.Now().UnixMilli()

	libMu.Lock()
	lib = l
	known = k
	libMu.Unlock()

	mu.Lock()
	buildOrder()
	broadcastLocked("library", map[string]any{"version": l.Version})
	pushStateLocked()
	mu.Unlock()
	return toConvert
}

var lastConvertNotes []string

const pptScript = `param([string]$Src, [string]$Out)
$ErrorActionPreference = 'Stop'
$app = New-Object -ComObject PowerPoint.Application
try {
  $p = $app.Presentations.Open($Src, -1, 0, 0)
  $w = 1920
  $h = [int][Math]::Round(1920 * $p.PageSetup.SlideHeight / $p.PageSetup.SlideWidth)
  $n = 0
  foreach ($s in $p.Slides) {
    if ($s.SlideShowTransition.Hidden -eq -1) { continue }
    $n++
    $s.Export((Join-Path $Out ('slide-{0:D3}.png' -f $n)), 'PNG', $w, $h)
  }
  $p.Close()
} finally {
  if ($app.Presentations.Count -eq 0) { $app.Quit() }
}
`

func convertDeck(src, out string) error {
	os.RemoveAll(out)
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	ext := strings.ToLower(filepath.Ext(src))
	var err error
	if runtime.GOOS == "windows" && ext != ".pdf" {
		script := filepath.Join(os.TempDir(), "tally-export.ps1")
		if err = os.WriteFile(script, []byte(pptScript), 0o644); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", script, "-Src", src, "-Out", out)
		hideWindow(cmd)
		var b []byte
		b, err = cmd.CombinedOutput()
		if ctx.Err() == context.DeadlineExceeded {
			return fmt.Errorf("PowerPoint took too long. Open PowerPoint on the laptop once to check for a popup, then tap Rescan media")
		}
		if err != nil {
			msg := strings.TrimSpace(string(b))
			if strings.Contains(msg, "80040154") || strings.Contains(strings.ToLower(msg), "class not registered") {
				return fmt.Errorf("PowerPoint is not installed. Export the slides as PNG images into a folder in media/slides")
			}
			if len(msg) > 300 {
				msg = msg[:300]
			}
			return fmt.Errorf("PowerPoint export failed: %s", msg)
		}
	} else {
		err = convertWithLibreOffice(src, out)
		if err != nil {
			return err
		}
	}
	if len(imagesIn(out)) == 0 {
		return fmt.Errorf("no slides came out")
	}
	return os.WriteFile(filepath.Join(out, ".done"), []byte("ok"), 0o644)
}

func findTool(names ...string) string {
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	return ""
}

func convertWithLibreOffice(src, out string) error {
	pdftoppm := findTool("pdftoppm")
	if pdftoppm == "" {
		return fmt.Errorf("needs pdftoppm (poppler-utils) to turn this into slides, or export the slides as images into a folder in media/slides")
	}
	pdf := src
	if strings.ToLower(filepath.Ext(src)) != ".pdf" {
		soffice := findTool("soffice", "libreoffice")
		if soffice == "" {
			return fmt.Errorf("needs PowerPoint (Windows) or LibreOffice to read this file. Or export the slides as images into a folder in media/slides")
		}
		tmp, _ := os.MkdirTemp("", "pc-slides")
		defer os.RemoveAll(tmp)
		cmd := exec.Command(soffice, "--headless", "--convert-to", "pdf", "--outdir", tmp, src)
		if b, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("LibreOffice failed: %s", strings.TrimSpace(string(b)))
		}
		pdf = filepath.Join(tmp, strings.TrimSuffix(filepath.Base(src), filepath.Ext(src))+".pdf")
	}
	cmd := exec.Command(pdftoppm, "-png", "-scale-to-x", "1920", "-scale-to-y", "-1", pdf, filepath.Join(out, "slide"))
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("pdftoppm failed: %s", strings.TrimSpace(string(b)))
	}
	return nil
}

func natLess(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	ra, rb := []rune(a), []rune(b)
	i, j := 0, 0
	for i < len(ra) && j < len(rb) {
		if unicode.IsDigit(ra[i]) && unicode.IsDigit(rb[j]) {
			si := i
			for i < len(ra) && unicode.IsDigit(ra[i]) {
				i++
			}
			sj := j
			for j < len(rb) && unicode.IsDigit(rb[j]) {
				j++
			}
			na := strings.TrimLeft(string(ra[si:i]), "0")
			nb := strings.TrimLeft(string(rb[sj:j]), "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			continue
		}
		if ra[i] != rb[j] {
			return ra[i] < rb[j]
		}
		i++
		j++
	}
	return len(ra)-i < len(rb)-j
}

func playlistsFrom(music []MediaFile) []Playlist {
	byFolder := map[string][]string{}
	var names []string
	for _, m := range music {
		parts := strings.SplitN(m.Path, "/", 3)
		if len(parts) < 3 {
			continue
		}
		if _, ok := byFolder[parts[1]]; !ok {
			names = append(names, parts[1])
		}
		byFolder[parts[1]] = append(byFolder[parts[1]], m.Path)
	}
	sort.Slice(names, func(i, j int) bool { return natLess(names[i], names[j]) })
	var out []Playlist
	for _, n := range names {
		out = append(out, Playlist{Name: n, Tracks: byFolder[n]})
	}
	return out
}

var unsupported = map[string]string{
	".heic": "iPhone photos (.heic) can't be shown. On the iPhone set Camera > Formats > Most Compatible, or save them as JPG",
	".heif": "HEIF photos can't be shown. Save them as JPG",
	".tif":  "TIFF pictures can't be shown. Save them as JPG or PNG",
	".tiff": "TIFF pictures can't be shown. Save them as JPG or PNG",
	".avi":  "AVI videos won't play. Convert them to MP4",
	".wmv":  "WMV videos won't play. Convert them to MP4",
	".flv":  "FLV videos won't play. Convert them to MP4",
	".mpg":  "MPG videos won't play. Convert them to MP4",
	".mpeg": "MPEG videos won't play. Convert them to MP4",
	".3gp":  "3GP videos won't play. Convert them to MP4",
	".wma":  "WMA songs won't play. Convert them to MP3",
	".aiff": "AIFF songs won't play. Convert them to MP3",
	".aif":  "AIFF songs won't play. Convert them to MP3",
	".key":  "Keynote files can't be read. Export them as PowerPoint or as images",
	".docx": "Word files can't be shown. Save the pages as images or PDF",
}

func unsupportedNotes() []string {
	counts := map[string]int{}
	filepath.WalkDir(mediaDir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") && p != mediaDir {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.IsDir() {
			if _, ok := unsupported[strings.ToLower(filepath.Ext(d.Name()))]; ok {
				counts[strings.ToLower(filepath.Ext(d.Name()))]++
			}
		}
		return nil
	})
	var out []string
	for ext, n := range counts {
		word := "files"
		if n == 1 {
			word = "file"
		}
		out = append(out, fmt.Sprintf("%d %s skipped. %s.", n, word, unsupported[ext]))
	}
	sort.Strings(out)
	return out
}

func mediaSignature() string {
	h := sha1.New()
	filepath.WalkDir(mediaDir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") && p != mediaDir {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if info, err := d.Info(); err == nil && !d.IsDir() {
			fmt.Fprintf(h, "%s|%d|%d\n", p, info.Size(), info.ModTime().UnixNano())
		}
		return nil
	})
	return hex.EncodeToString(h.Sum(nil))
}

func watchMedia() {
	last := mediaSignature()
	pending := ""
	for range time.Tick(4 * time.Second) {
		sig := mediaSignature()
		switch {
		case sig == last:
			pending = ""
		case sig == pending:
			last = sig
			pending = ""
			fmt.Println("  Media folder changed. Updating the list.")
			go scanLibrary(true)
		default:
			pending = sig
		}
	}
}
