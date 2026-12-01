package main

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"
)

type Item struct {
	Kind  string `json:"kind"`
	Path  string `json:"path"`
	Deck  string `json:"deck,omitempty"`
	Index int    `json:"index"`
	Total int    `json:"total,omitempty"`
	Loop  bool   `json:"loop,omitempty"`
	Muted bool   `json:"muted,omitempty"`
	Seq   int64  `json:"seq"`
}

type Music struct {
	Track    string `json:"track"`
	Seq      int64  `json:"seq"`
	Playing  bool   `json:"playing"`
	Volume   int    `json:"volume"`
	Shuffle  bool   `json:"shuffle"`
	Playlist string `json:"playlist"`
	Repeat   string `json:"repeat"`
	Next     string `json:"next"`
}

type Text struct {
	Message string `json:"message"`
	Style   string `json:"style"`
	Visible bool   `json:"visible"`
	Seq     int64  `json:"seq"`
}

type State struct {
	Main         *Item   `json:"main"`
	Bg           *Item   `json:"bg"`
	Music        Music   `json:"music"`
	VideoPlaying bool    `json:"videoPlaying"`
	VideoVolume  int     `json:"videoVolume"`
	SoundVolume  int     `json:"soundVolume"`
	Duck         bool    `json:"duck"`
	DuckLevel    int     `json:"duckLevel"`
	Fade         float64 `json:"fade"`
	Crossfade    float64 `json:"crossfade"`
	AfterVideo   string  `json:"afterVideo"`
	Black        bool    `json:"black"`
	Welcome      bool    `json:"welcome"`
	Text         Text    `json:"text"`
	Status       string  `json:"status"`
	LastDeck     string  `json:"lastDeck"`
	LastIndex    int     `json:"lastIndex"`
	Remotes      int     `json:"remotes"`
	Shows        int     `json:"shows"`
	Primary      int64   `json:"primary"`
	Version      int64   `json:"version"`
}

type client struct {
	ch   chan []byte
	show bool
	role string
	id   int64
}

var (
	mu          sync.Mutex
	st          State
	seq         int64
	order       []string
	clients     = map[*client]bool{}
	lastStatus  json.RawMessage
	statusStale bool
	lastSave    time.Time
	musicErrs   int
)

func nextSeq() int64 { seq++; return seq }

func resumeInfo() map[string]any {
	var s struct {
		Music struct {
			Seq int64   `json:"seq"`
			Pos float64 `json:"pos"`
		} `json:"music"`
		Video *struct {
			Seq int64   `json:"seq"`
			Pos float64 `json:"pos"`
		} `json:"video"`
		At int64 `json:"at"`
	}
	out := map[string]any{}
	if lastStatus == nil || json.Unmarshal(lastStatus, &s) != nil {
		return out
	}
	out["musicSeq"], out["musicPos"] = s.Music.Seq, s.Music.Pos
	if s.Video != nil {
		out["videoSeq"], out["videoPos"] = s.Video.Seq, s.Video.Pos
	}
	if !statusStale {
		out["at"] = s.At
	}
	return out
}

func initState() {
	seq = time.Now().UnixMilli()
	st = State{
		Music:       Music{Volume: 70, Repeat: "all"},
		VideoVolume: 100,
		SoundVolume: 80,
		Duck:        true,
		DuckLevel:   15,
		Fade:        0.6,
		Crossfade:   4,
		AfterVideo:  "clear",
		Welcome:     true,
		Text:        Text{Style: "center"},
	}
}

func broadcastLocked(event string, data any) {
	b, _ := json.Marshal(data)
	msg := []byte(fmt.Sprintf("event: %s\ndata: %s\n\n", event, b))
	for c := range clients {
		select {
		case c.ch <- msg:
		default:
		}
	}
}

func pushStateLocked() {
	st.Version++
	st.Remotes, st.Shows = 0, 0
	var primary int64
	for c := range clients {
		switch c.role {
		case "show":
			st.Shows++
			if primary == 0 || c.id < primary {
				primary = c.id
			}
		case "mirror":
		default:
			st.Remotes++
		}
	}
	if primary != st.Primary {
		st.Primary = primary
		if primary != 0 {
			fx("primary", map[string]any{"id": primary, "resume": resumeInfo()})
		}
	}

	st.Music.Next = peekNext()
	broadcastLocked("state", st)
	saveSoonLocked()
}

func handleEvents(w http.ResponseWriter, r *http.Request) {
	if !authorized(r) {
		http.Error(w, "wrong code", http.StatusUnauthorized)
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "no streaming", 500)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	role := r.URL.Query().Get("role")
	if role == "show" && !isLocal(r) {
		role = "mirror"
	}
	c := &client{ch: make(chan []byte, 64), show: role == "show" || role == "mirror", role: role}

	mu.Lock()
	c.id = nextSeq()
	if b, err := json.Marshal(map[string]any{"id": c.id, "resume": resumeInfo()}); err == nil {
		c.ch <- []byte(fmt.Sprintf("event: hello\ndata: %s\n\n", b))
	}
	clients[c] = true
	pushStateLocked()
	if lastStatus != nil {
		c.ch <- []byte(fmt.Sprintf("event: status\ndata: %s\n\n", lastStatus))
	}
	mu.Unlock()

	defer func() {
		mu.Lock()
		delete(clients, c)
		pushStateLocked()
		mu.Unlock()
	}()

	fmt.Fprint(w, "retry: 1500\n\n")
	fl.Flush()
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case m := <-c.ch:
			w.Write(m)
			fl.Flush()
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		}
	}
}

func handleReport(w http.ResponseWriter, r *http.Request) {
	if !isLocal(r) && !authorized(r) {
		http.Error(w, "no", 401)
		return
	}
	var rep struct {
		Event  string          `json:"event"`
		Track  string          `json:"track"`
		Path   string          `json:"path"`
		Where  string          `json:"where"`
		Seq    int64           `json:"seq"`
		Status json.RawMessage `json:"status"`
	}
	json.NewDecoder(r.Body).Decode(&rep)
	mu.Lock()
	defer mu.Unlock()
	switch rep.Event {
	case "musicEnded":
		if rep.Seq == st.Music.Seq && st.Music.Playing {
			if !advance(1, false) {
				st.Music.Playing = false
			}
			pushStateLocked()
		}
	case "mediaError":
		name := strings.TrimSuffix(path.Base(rep.Path), path.Ext(rep.Path))
		var text string
		switch rep.Where {
		case "main":
			if st.Main != nil && st.Main.Seq == rep.Seq {
				st.Main = nil
				st.VideoPlaying = false
				pushStateLocked()
			}
		case "bg":
			if st.Bg != nil && st.Bg.Seq == rep.Seq {
				st.Bg = nil
				pushStateLocked()
			}
		}
		if rep.Where == "music" {
			musicErrs++
		}
		if rep.Where == "music" && musicErrs >= 5 {
			st.Music.Playing = false
			musicErrs = 0
			pushStateLocked()
			text = "Stopped the music: 5 songs in a row couldn't play. Check the music folder."
		} else {
			switch kindOf(rep.Path) {
			case "video":
				text = "\"" + name + "\" can't play on this laptop. Convert it to MP4 (H.264), then try again."
			case "audio":
				text = "Skipped \"" + name + "\". It can't play on this laptop. Convert it to MP3."
			default:
				text = "\"" + name + "\" can't be shown. Save it again as JPG or PNG."
			}
		}
		b, _ := json.Marshal(map[string]string{"text": text})
		msg := []byte(fmt.Sprintf("event: notice\ndata: %s\n\n", b))
		for c := range clients {
			if !c.show {
				select {
				case c.ch <- msg:
				default:
				}
			}
		}
	case "videoEnded":
		if st.Main != nil && st.Main.Kind == "video" && st.Main.Seq == rep.Seq && !st.Main.Loop {
			st.VideoPlaying = false
			if st.AfterVideo == "clear" {
				st.Main = nil
			}
			pushStateLocked()
		}
	}
	if rep.Status != nil {
		lastStatus = rep.Status
		statusStale = false
		var p struct {
			Music struct{ Pos float64 } `json:"music"`
		}
		if json.Unmarshal(rep.Status, &p) == nil && p.Music.Pos > 3 {
			musicErrs = 0
		}
		if st.Music.Playing && time.Since(lastSave) > 10*time.Second {
			saveSoonLocked()
		}
		b := []byte(fmt.Sprintf("event: status\ndata: %s\n\n", rep.Status))
		for c := range clients {
			if !c.show {
				select {
				case c.ch <- b:
				default:
				}
			}
		}
	}
	w.WriteHeader(204)
}

type Cmd struct {
	Action  string   `json:"action"`
	Path    string   `json:"path"`
	Kind    string   `json:"kind"`
	Deck    string   `json:"deck"`
	Index   int      `json:"index"`
	Value   *float64 `json:"value"`
	On      *bool    `json:"on"`
	Loop    bool     `json:"loop"`
	Muted   bool     `json:"muted"`
	Message string   `json:"message"`
	Style   string   `json:"style"`
	Key     string   `json:"key"`
	Str     string   `json:"str"`
}

func handleCmd(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", 405)
		return
	}
	if !authorized(r) {
		http.Error(w, "wrong code", http.StatusUnauthorized)
		return
	}
	var c Cmd
	if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	mu.Lock()
	msg := apply(c, !isLocal(r))
	pushStateLocked()
	mu.Unlock()
	writeJSON(w, map[string]any{"ok": msg == "", "error": msg})
}

func fx(kind string, data map[string]any) {
	if data == nil {
		data = map[string]any{}
	}
	data["kind"] = kind
	broadcastLocked("fx", data)
}

func boolArg(c Cmd, cur bool) bool {
	if c.On != nil {
		return *c.On
	}
	return !cur
}

func num(c Cmd, def float64) float64 {
	if c.Value != nil {
		return *c.Value
	}
	return def
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func apply(c Cmd, fromRemote bool) string {
	if fromRemote && st.Welcome && c.Action != "welcome" && !strings.HasPrefix(c.Action, "show.") && c.Action != "library.rescan" {
		st.Welcome = false
	}
	if strings.HasPrefix(c.Action, "music.") && strings.HasPrefix(st.Status, "Tally restarted") {
		st.Status = ""
	}
	switch c.Action {
	case "main.show":
		if !libHas(c.Path) {
			return "file not found"
		}
		kind := kindOf(c.Path)
		st.Main = &Item{Kind: kind, Path: c.Path, Loop: c.Loop, Muted: c.Muted, Seq: nextSeq()}
		st.VideoPlaying = kind == "video"
		st.Black = false
	case "main.clear":
		st.Main = nil
		st.VideoPlaying = false
	case "bg.set":
		if !libHas(c.Path) {
			return "file not found"
		}
		st.Bg = &Item{Kind: kindOf(c.Path), Path: c.Path, Seq: nextSeq(), Loop: true, Muted: true}
	case "bg.clear":
		st.Bg = nil
	case "video.toggle":
		if st.Main != nil && st.Main.Kind == "video" {
			st.VideoPlaying = boolArg(c, st.VideoPlaying)
		}
	case "video.restart":
		if st.Main != nil && st.Main.Kind == "video" {
			st.VideoPlaying = true
			fx("videoSeek", map[string]any{"t": 0})
		}
	case "video.seek":
		fx("videoSeek", map[string]any{"t": num(c, 0)})
	case "video.volume":
		st.VideoVolume = clamp(int(num(c, 100)), 0, 100)
	case "sound.volume":
		st.SoundVolume = clamp(int(num(c, 80)), 0, 100)
	case "video.loop":
		if st.Main != nil && st.Main.Kind == "video" {
			st.Main.Loop = boolArg(c, st.Main.Loop)
		}

	case "slide.open":
		return openSlide(c.Deck, c.Index)
	case "slide.next", "slide.prev":
		d := 1
		if c.Action == "slide.prev" {
			d = -1
		}
		if st.Main != nil && st.Main.Kind == "slide" {
			return openSlide(st.Main.Deck, st.Main.Index+d)
		}
		if st.LastDeck != "" {
			return openSlide(st.LastDeck, st.LastIndex)
		}
		if decks := libDecks(); len(decks) > 0 {
			return openSlide(decks[0], 0)
		}
		return "no slides"

	case "music.playlist":
		if _, ok := libPlaylist(c.Str); !ok && c.Str != "" {
			return "playlist not found"
		}
		st.Music.Playlist = c.Str
		st.Music.Track = ""
		buildOrder()
		if len(order) == 0 {
			return "this playlist has no songs"
		}
		st.Music.Track = order[0]
		st.Music.Seq = nextSeq()
		st.Music.Playing = true
	case "music.play":
		if c.Path != "" {
			if !libHas(c.Path) {
				return "file not found"
			}
			pl := st.Music.Playlist
			if c.Str != "" || c.Key == "playlist" {
				pl = c.Str
			}
			if tracks, _ := libPlaylist(pl); !contains(tracks, c.Path) {
				pl = ""
			}
			st.Music.Track = c.Path
			if pl != st.Music.Playlist {
				st.Music.Playlist = pl
			}
			buildOrder()
			st.Music.Seq = nextSeq()
		} else if st.Music.Track == "" {
			if !advance(1, true) {
				return "no music in the music folder"
			}
		}
		st.Music.Playing = true
	case "music.pause":
		st.Music.Playing = false
	case "music.toggle":
		if !st.Music.Playing && st.Music.Track == "" {
			if !advance(1, true) {
				return "no music in the music folder"
			}
		}
		st.Music.Playing = boolArg(c, st.Music.Playing)
	case "music.next":
		advance(1, true)
		st.Music.Playing = true
	case "music.prev":
		var pos float64
		var s struct {
			Music struct{ Pos float64 } `json:"music"`
		}
		if json.Unmarshal(lastStatus, &s) == nil {
			pos = s.Music.Pos
		}
		if pos > 4 {
			fx("musicSeek", map[string]any{"t": 0})
		} else {
			advance(-1, true)
		}
		st.Music.Playing = true
	case "music.seek":
		fx("musicSeek", map[string]any{"t": num(c, 0)})
	case "music.volume":
		st.Music.Volume = clamp(int(num(c, 70)), 0, 100)
	case "music.shuffle":
		st.Music.Shuffle = boolArg(c, st.Music.Shuffle)
		buildOrder()
	case "music.repeat":
		switch c.Str {
		case "off", "all", "one":
			st.Music.Repeat = c.Str
		default:
			switch st.Music.Repeat {
			case "off":
				st.Music.Repeat = "all"
			case "all":
				st.Music.Repeat = "one"
			default:
				st.Music.Repeat = "off"
			}
		}

	case "sound.play":
		if !libHas(c.Path) {
			return "file not found"
		}
		fx("sound", map[string]any{"path": c.Path})
	case "sound.stop":
		fx("soundStop", nil)

	case "text.set":
		st.Text.Message = strings.TrimSpace(c.Message)
		if c.Style != "" {
			st.Text.Style = c.Style
		}
		st.Text.Visible = st.Text.Message != ""
		st.Text.Seq = nextSeq()
	case "text.hide":
		st.Text.Visible = false

	case "black":
		st.Black = boolArg(c, st.Black)
	case "welcome":
		st.Welcome = boolArg(c, st.Welcome)
	case "stop.all":
		st.Music.Playing = false
		st.Main = nil
		st.VideoPlaying = false
		fx("soundStop", nil)

	case "settings":
		switch c.Key {
		case "duck":
			st.Duck = boolArg(c, st.Duck)
		case "duckLevel":
			st.DuckLevel = clamp(int(num(c, 15)), 0, 100)
		case "fade":
			st.Fade = max(0, min(5, num(c, 0.6)))
		case "crossfade":
			st.Crossfade = max(0, min(15, num(c, 4)))
		case "afterVideo":
			if c.Str == "clear" || c.Str == "hold" {
				st.AfterVideo = c.Str
			}
		}

	case "library.rescan":
		go scanLibrary(true)
	case "show.open":
		if st.Shows > 0 {
			return "The show screen is already open on the laptop. Use Reload show screen if it looks stuck."
		}
		go openShowWindow()
	case "show.reload":
		fx("reload", nil)
	default:
		return "unknown action " + c.Action
	}
	return ""
}

func openSlide(deck string, idx int) string {
	slides := libDeck(deck)
	if len(slides) == 0 {
		return "deck not found"
	}
	idx = clamp(idx, 0, len(slides)-1)
	if st.Main != nil && st.Main.Kind == "slide" && st.Main.Deck == deck && st.Main.Index == idx {
		return ""
	}
	st.Main = &Item{Kind: "slide", Path: slides[idx], Deck: deck, Index: idx, Total: len(slides), Seq: nextSeq()}
	st.VideoPlaying = false
	st.LastDeck, st.LastIndex = deck, idx
	st.Black = false
	return ""
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func buildOrder() {
	tracks, ok := libPlaylist(st.Music.Playlist)
	if !ok {
		st.Music.Playlist = ""
	}
	order = append([]string(nil), tracks...)
	if st.Music.Shuffle {
		rand.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
		for i, t := range order {
			if t == st.Music.Track {
				order[0], order[i] = order[i], order[0]
				break
			}
		}
	}
}

func orderIndex() int {
	for i, t := range order {
		if t == st.Music.Track {
			return i
		}
	}
	return -1
}

func peekNext() string {
	if len(order) == 0 {
		return ""
	}
	if st.Music.Repeat == "one" && st.Music.Track != "" {
		return st.Music.Track
	}
	i := orderIndex()
	if i+1 < len(order) {
		return order[i+1]
	}
	if st.Music.Repeat == "all" {
		return order[0]
	}
	return ""
}

func advance(d int, manual bool) bool {
	if len(order) == 0 {
		buildOrder()
		if len(order) == 0 {
			return false
		}
	}
	if !manual && st.Music.Repeat == "one" && st.Music.Track != "" {
		st.Music.Seq = nextSeq()
		return true
	}
	i := orderIndex() + d
	if i >= len(order) {
		if !manual && st.Music.Repeat != "all" {
			return false
		}
		if st.Music.Shuffle {
			cur := st.Music.Track
			buildOrder()
			if len(order) > 1 && order[0] == cur {
				order[0], order[1] = order[1], order[0]
			}
		}
		i = 0
	}
	if i < 0 {
		i = len(order) - 1
	}
	st.Music.Track = order[i]
	st.Music.Seq = nextSeq()
	return true
}
