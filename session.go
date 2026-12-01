package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

type session struct {
	State      State           `json:"state"`
	LastStatus json.RawMessage `json:"lastStatus"`
	Saved      int64           `json:"saved"`
}

var (
	saveTimer *time.Timer
	restored  bool
)

func sessionFile() string { return filepath.Join(baseDir, "session.json") }

func saveSoonLocked() {
	if !restored {
		return
	}
	if saveTimer != nil {
		saveTimer.Stop()
	}
	lastSave = time.Now()
	saveTimer = time.AfterFunc(time.Second, func() {
		mu.Lock()
		b, err := json.Marshal(session{State: st, LastStatus: lastStatus, Saved: time.Now().Unix()})
		mu.Unlock()
		if err == nil {
			tmp := sessionFile() + ".tmp"
			if os.WriteFile(tmp, b, 0o644) == nil {
				os.Rename(tmp, sessionFile())
			}
		}
	})
}

func restoreSession() {
	mu.Lock()
	defer mu.Unlock()
	if restored {
		return
	}
	restored = true
	b, err := os.ReadFile(sessionFile())
	if err != nil {
		return
	}
	var ss session
	if json.Unmarshal(b, &ss) != nil {
		return
	}
	old := ss.State
	if old.Main != nil && libHas(old.Main.Path) {
		st.Main = old.Main
		st.VideoPlaying = false
	}
	if old.Bg != nil && libHas(old.Bg.Path) {
		st.Bg = old.Bg
	}
	if old.Music.Track != "" && libHas(old.Music.Track) {
		st.Music.Track = old.Music.Track
		st.Music.Seq = old.Music.Seq
		st.Music.Playlist = old.Music.Playlist
	}
	st.Music.Volume = old.Music.Volume
	st.Music.Shuffle = old.Music.Shuffle
	if r := old.Music.Repeat; r == "off" || r == "all" || r == "one" {
		st.Music.Repeat = r
	}
	st.Music.Playing = false
	st.VideoVolume = old.VideoVolume
	st.Duck, st.DuckLevel = old.Duck, old.DuckLevel
	st.Fade, st.Crossfade, st.AfterVideo = old.Fade, old.Crossfade, old.AfterVideo
	st.Text = old.Text
	st.LastDeck, st.LastIndex = old.LastDeck, old.LastIndex
	lastStatus = ss.LastStatus
	statusStale = true
	if ss.State.SoundVolume > 0 {
		st.SoundVolume = ss.State.SoundVolume
	}
	if st.Main != nil || st.Bg != nil || st.Music.Track != "" {
		st.Welcome = false
		if st.Music.Track != "" {
			st.Status = "Tally restarted and picked up where it was. Music is paused. Tap play to continue."
		}
	}
	buildOrder()
	pushStateLocked()
}
